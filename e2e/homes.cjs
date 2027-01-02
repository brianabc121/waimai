// 房屋 in a real browser (docs/HOMES_DESIGN.md, the first batch): a new
// customer opens the plaza's seventh channel 房屋 in Makati and lists their
// own flat to rent from its corner (the community's first words and a picture
// of themselves once; four steps: 出租 · 整租 · 房东本人, three photos drawn in
// the page, the building picked on the map, ₱25,000 a month with one ahead
// and two of deposit, what one pays on moving in worked out as ₱75,000, the
// notes once). A new account's home waits for the platform, whose 房屋 page
// lists it and lets it out from its case. A neighbour finds it in 租房, the
// filters keep it (1 室) or leave it out (from ₱30,000), opens it: 入住先付
// ₱75,000, 签之前要知道的 says 没写 where nothing was said; signs in to see
// its number, asks 还在租吗 and lands in the conversation pinned to the home.
// The lister sees one chat on their page, marks it 谈着呢, then 已租出; the
// list shows it greyed as 已租出 for a few days. On a computer the list has the side cards.
// Usage: BASE_URL=http://localhost:8080 node e2e/homes.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { backKept, patientReads } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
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
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
}
async function gate(page, name) {
  await page.waitForSelector(tid('meetup-gate'))
  await page.fill(tid('gate-nickname'), name)
  await page.check(tid('gate-age'))
  await page.check(tid('gate-rules'))
  await page.click(tid('gate-go'))
  await page.waitForSelector(tid('meetup-gate'), { state: 'detached' })
}
// a picture drawn in the page, different every run and every n (the same
// picture as another home's is held for the platform, FY29)
async function picture(page, n, name = 'room.png') {
  const b64 = await page.evaluate(([seed, k]) => {
    const c = document.createElement('canvas'); c.width = 800; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = `hsl(${(seed + k * 97) % 360} 30% 88%)`; g.fillRect(0, 0, 800, 600)
    for (let i = 0; i < 16; i++) { g.fillStyle = `hsl(${(seed * 31 + k * 13 + i * 47) % 360} 60% 50%)`; g.fillRect((seed * 11 + k * 29 + i * 83) % 700, (seed * 5 + k * 17 + i * 61) % 500, 90, 90) }
    return c.toDataURL('image/png').split(',')[1]
  }, [stamp, n])
  return { name, mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}
// the channel settles on a city, or asks for one first
async function toMakati(page, id) {
  await page.waitForSelector(tid('homes-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=homes-list]') || document.querySelector('[data-testid=homes-none]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('homes-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.waitForSelector(tid('homes-list'), { state: 'attached' })
}
const card = (page, code) => page.locator(`${tid('homes-list')} ${tid('home-card')}[data-code="${code}"]`)
// the list loads again after the filters change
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

// ---- a new customer lists their own flat to rent ----
const lin = await open()
await lin.goto(BASE + '/homes')
await toMakati(lin, makati.id)
await lin.waitForSelector(`${tid('plaza-ch-homes')}.router-link-active, ${tid('plaza-ch-homes')}[aria-current]`)
await shot(lin, 'homes-01-list')
await lin.click(tid('homes-new'))
await signIn(lin)
await lin.waitForURL(u => u.pathname === '/homes/new')
await gate(lin, `林房东${stamp}`)
// a home needs a picture of the lister (FY20)
await lin.waitForSelector(tid('home-form-avatar'))
await lin.setInputFiles(tid('home-avatar-file'), await picture(lin, 9, 'me.png'))
await lin.waitForSelector(`${tid('home-form')}[data-step="1"]`)
step('a new customer opens 房屋 in Makati; 发布房源 signs them in, asks the community\'s first words and a picture of themselves')

await lin.click(tid('home-f-rent'))
await lin.check(`${tid('home-f-kind')}[data-kind=whole]`)
await lin.check(`${tid('home-f-role')}[data-role=owner]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="2"]`)
expect(await lin.isDisabled(tid('home-f-next')), 'three photos first')
await lin.setInputFiles(tid('home-f-photo'), [await picture(lin, 1), await picture(lin, 2), await picture(lin, 3)])
await lin.waitForFunction(() => document.querySelectorAll('[data-testid=home-f-photos] .ph img').length === 3)
await lin.waitForSelector(`${tid('home-f-next')}:not([disabled])`)
await shot(lin, 'homes-02-form-photos')
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="3"]`)
await lin.click(tid('home-f-pick'))
await lin.click(tid('pin-confirm') + ':not([disabled])')
const building = `Palm Grove Tower ${stamp}`
await lin.fill(tid('home-f-building'), building)
await lin.fill(tid('home-f-area'), 'Makati')
await lin.fill(tid('home-f-beds'), '1')
await lin.fill(tid('home-f-baths'), '1')
await lin.fill(tid('home-f-size'), '42')
await lin.click(`${tid('home-f-furnish')}[data-furnish=full]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await lin.fill(tid('home-f-price'), '25000')
// above the rent-control line: the country's caps (3 and 3)
await lin.selectOption(tid('home-f-advance'), '1')
await lin.selectOption(tid('home-f-deposit'), '2')
expect((await lin.innerText(tid('home-f-caps'))).includes('押'), 'the caps under the months')
await lin.waitForFunction(() => /75,000/.test(document.querySelector('[data-testid=home-f-upfront]')?.textContent ?? ''))
await lin.selectOption(tid('home-f-fee-assoc'), 'in')
const title = `Palm Grove 高层一房 家具全 ${stamp}`
await lin.fill(tid('home-f-title'), title)
await lin.fill(tid('home-f-intro'), '近 Ayala 地铁，走路 5 分钟到商场。')
const mobile = '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
await lin.fill(tid('home-f-phone'), mobile)
await lin.waitForSelector(tid('home-notes'))
await lin.waitForSelector(tid('home-held'))
await lin.check(tid('home-notes-ok'))
await shot(lin, 'homes-03-form-price')
await lin.click(tid('home-f-publish'))
await lin.waitForURL(u => /^\/homes\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(lin.url()).pathname.split('/')[2]
await lin.waitForSelector(`${tid('home-mine')}[data-status=pending]`)
await shot(lin, 'homes-04-page-pending')
step(`four steps (出租 · 整租 · 房东本人, three photos, the building on the map, ₱25,000 with 押二付一 = ₱75,000 on moving in), 发布须知 once; ${code} waits for the platform`)

// ---- the platform's 房屋 page lets it out from its case ----
await admin.goto(BASE + '/admin/community/homes')
const row = admin.locator(`${tid('cyh-row')}[data-code="${code}"]`)
await row.waitFor()
expect((await row.innerText()).includes(`林房东${stamp}`), 'its lister on the row')
await shot(admin, 'homes-05-admin')
const pending = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${code}`)).homes.find(h => h.code === code)
expect(pending && pending.case_id, `${code} waits with a case`)
await api(admin, 'POST', `/admin/community/cases/${pending.case_id}/decide`, { decision: 'keep' })
await lin.reload()
await lin.waitForSelector(`${tid('home-mine')}[data-status=published]`)
step('the platform\'s 房屋 page lists it with its lister; its case lets it out')

// ---- a neighbour finds it, filters, opens it, sees the number, asks ----
const wang = await open()
await wang.goto(BASE + '/homes')
await toMakati(wang, makati.id)
await card(wang, code).waitFor()
await wang.click(tid('homes-filter'))
await wang.waitForSelector(tid('homes-filter-sheet'))
await wang.click(`${tid('homes-sf-beds')}[data-beds="1"]`)
await wang.click(tid('homes-sf-done'))
await settled(wang)
await card(wang, code).waitFor()
await wang.click(tid('homes-filter'))
await wang.fill(tid('homes-sf-min'), '30000')
await wang.click(tid('homes-sf-done'))
await wang.waitForFunction((c) => !document.querySelector(`[data-testid=homes-list] [data-testid=home-card][data-code="${c}"]`), code)
await wang.click(tid('homes-filter'))
await wang.click(tid('homes-f-reset'))
await wang.click(tid('homes-sf-done'))
await card(wang, code).waitFor()
step('a neighbour finds it in 租房; 1 室 keeps it, from ₱30,000 leaves it out, 重置 brings it back')

await tap(card(wang, code))
await wang.waitForURL(u => u.pathname === `/homes/${code}`)
await wang.waitForSelector(`${tid('home-page')}[data-phase=open]`)
expect((await wang.innerText(tid('home-title'))).includes(title), 'its title')
expect((await wang.innerText(tid('home-upfront'))).includes('75,000'), '入住先付 ₱75,000')
expect((await wang.innerText(tid('home-needs'))).includes('没写'), '没写 where nothing was said')
await shot(wang, 'homes-06-page')
await tap(wang.locator(tid('home-reveal')))
await signIn(wang)
await wang.waitForURL(u => u.pathname === `/homes/${code}`)
await tap(wang.locator(tid('home-reveal')))
await wang.waitForSelector(tid('home-numbers'))
expect((await wang.innerText(tid('home-numbers'))).replace(/\D/g, '').includes(mobile.slice(-7)), 'its number')
step('its page: 入住先付 ₱75,000, 签之前要知道的 says 没写; signed in on the way, the number')

// ---- a heart given on the page shows on the list one goes back to ----
await wang.goto(BASE + '/homes')
await card(wang, code).waitFor()
expect(await card(wang, code).locator(tid('home-card-fav')).getAttribute('aria-pressed') === 'false', 'no heart yet')
await tap(card(wang, code))
await wang.waitForSelector(tid('home-page'))
await tap(wang.locator(tid('home-fav')))
await wang.waitForFunction(() => document.querySelector('[data-testid=home-fav]')?.classList.contains('on'))
await settled(wang)
await wang.click(`${tid('me-back')}:visible`)
await card(wang, code).waitFor()
expect(await card(wang, code).locator(tid('home-card-fav')).getAttribute('aria-pressed') === 'true', 'the heart is on the card')
await wang.goto(`${BASE}/homes/${code}`)
await wang.waitForSelector(tid('home-page'))
step('a heart given on the page of a home is on its card on the way back')

await tap(wang.locator(tid('home-quick')).first())
await wang.waitForURL(u => /^\/me\/deals\/\d+$/.test(u.pathname))
await wang.waitForSelector(`${tid('ldeal-pin')}[data-kind=house]`)
await wang.getByText('还在租吗').first().waitFor()
await shot(wang, 'homes-07-chat')
step('还在租吗 opens the conversation pinned to the home')

// ---- the lister: one chat, 谈着呢, then 已租出 ----
await lin.reload()
await lin.waitForFunction(() => /1 人聊过/.test(document.querySelector('[data-testid=home-mine-stats]')?.textContent ?? ''))
await lin.click(tid('home-talking'))
await lin.waitForSelector(`${tid('home-page')}[data-phase=talking]`)
await lin.click(tid('home-done'))
await lin.waitForSelector(`${tid('home-page')}[data-ended=done]`)
await shot(lin, 'homes-08-done')
await wang.goto(BASE + '/homes')
await wang.waitForSelector(tid('homes-list'), { state: 'attached' })
await wang.waitForSelector(`${tid('homes-list')} ${tid('home-card')}[data-code="${code}"][data-phase=done]`)
await shot(wang, 'homes-09-list-done')
step('the lister sees one chat, marks it 谈着呢 and then 已租出; the list shows it 已租出 for a few days')

// ---- on a computer: tiles, 我的房屋 and the advice on the right, the map only once asked for ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/homes')
await toMakati(pc, makati.id)
await pc.waitForSelector(tid('homes-side-mine'))
await pc.waitForSelector(tid('homes-safety'))
expect(!(await pc.locator(tid('homes-map-box')).count()), 'no map on a computer at first')
await shot(pc, 'homes-10-pc')
// nothing found: one card that says so, and 重设 gives the list back
const none = `Nothing${Date.now() % 100000}`
await pc.fill(`${tid('homes-search')}:visible`, none)
await pc.press(`${tid('homes-search')}:visible`, 'Enter')
await pc.waitForSelector(tid('homes-none-reset'))
expect((await pc.innerText(tid('homes-none'))).includes(none), 'it says what was searched')
await pc.click(tid('homes-none-reset'))
await pc.locator(`${tid('homes-list')} ${tid('home-card')}`).first().waitFor()
expect(await pc.inputValue(`${tid('homes-search')}:visible`) === '', 'the search box is empty again')
step('on a computer the homes are tiles with 我的房屋 and the advice against scams beside them, no map; a search with nothing says so and 重设 gives them back')

// ---- 返回 on a home's page on a computer (docs/POST_PAGE_DESIGN.md §9) ----
await pc.click(tid('homes-f-beds'))
await pc.click('[data-beds="1"]')
await pc.keyboard.press('Escape')
await settled(pc)
const bedsOn = () => pc.evaluate(() => document.querySelector('[data-testid=homes-f-beds]')?.textContent.trim())
const chosen = await bedsOn()
const home = { card: card(pc, code), link: card(pc, code).locator(tid('home-card-title')) }
await backKept(pc, { ...home, over: 'home-media', shot: () => shot(pc, 'homes-11-pc-back') })
expect(await bedsOn() === chosen, `the filter is kept: ${chosen}`)
await backKept(pc, { ...home, over: 'home-media', home: '/homes' })
await pc.waitForSelector(tid('homes-list'), { state: 'attached' })
step("on a computer 返回 over a home's page leads back to the list with its filter and its place; opened by a link, to the channel")

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('homes: all good')
})().catch(e => { console.error(e); process.exit(1) })
