// 活动召集 in a real browser (docs/MEETUP_DESIGN.md, the first part): a new
// customer opens the plaza's channel 活动 in Makati and starts a meetup from
// its corner, through the community's first words and 发起人须知 once, in
// three steps (a public place picked on the map, at least 3 to be on, AA in
// words, also in the feed); a new account's meetup waits for the platform,
// whose 活动 tab lists it and lets it out from the queue; a friend finds it
// in the channel, signs up from its page (signing in on the way) and is
// going, 还差 1 人成行; the host's 管理 lists her and 就这些人，去！ makes it
// on, and she is told 人凑齐了 in her messages; the post in the feed is the
// meetup's card; 我的活动 has it under 要参加; on a computer 返回 over its page
// leads back to the channel as it was, the card as her leaving made it; called
// off with a reason, the friend's page says why. The channel on a computer.
// Usage: BASE_URL=http://localhost:8080 node e2e/meetup.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { backKept } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// Makati, where the demo stores are
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  // on Manila's clock: the time typed is the place's (docs/MEETUP_DESIGN.md HZ5)
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation: MAKATI, permissions: ['geolocation'] })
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
// the channel settles on a city, or asks for one first
async function toMakati(page, id) {
  await page.waitForSelector(tid('meetups-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=meetups-list]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('meetups-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.locator(tid('meetups-none')).or(page.locator(tid('meetup-item'))).first().waitFor()
}

// ---- the platform: Makati's plaza open to customers ----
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

// ---- a new customer starts a meetup from the channel ----
const host = await open()
await host.goto(BASE + '/events')
await toMakati(host, makati.id)
await host.waitForSelector(`${tid('plaza-ch-events')}.router-link-active, ${tid('plaza-ch-events')}[aria-current]`)
await shot(host, 'hz-01-channel')
await host.click(tid('meetups-new'))
await signIn(host)
await host.waitForURL(u => u.pathname === '/events/new')
await host.waitForSelector(tid('meetup-gate'))
await host.fill(tid('gate-nickname'), `阿杰${stamp}`)
await host.check(tid('gate-age'))
await host.check(tid('gate-rules'))
await host.click(tid('gate-go'))
await host.waitForSelector(tid('meetup-form'))
step('a new customer opens 活动 in Makati and 发起活动 signs them in and asks for the community\'s first words')

const title = `周六羽毛球双打 ${stamp}`
await host.click('[data-cat=sport]')
await host.fill(tid('meetup-f-title'), title)
await host.fill(tid('meetup-f-intro'), '一起打双打，新手也欢迎。自带球拍，球我来准备。')
await shot(host, 'hz-02-form-1')
await host.click(tid('meetup-f-next'))
const d = new Date(Date.now() + 3 * 86400e3)
const pad = (n) => String(n).padStart(2, '0')
await host.fill(tid('meetup-f-starts'), `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T15:00`)
await host.click(tid('meetup-f-map'))
await host.click(tid('pin-confirm') + ':not([disabled])')
await host.fill(tid('meetup-f-place'), 'BGC 羽毛球馆 3 号场')
await host.fill(tid('meetup-f-max'), '6')
await host.check(tid('meetup-f-min-on'))
await host.fill(tid('meetup-f-min'), '3')
await host.selectOption(tid('meetup-f-plus'), '1')
await shot(host, 'hz-02-form-2')
await host.click(tid('meetup-f-next'))
await host.click('[data-fee=aa]')
await host.fill(tid('meetup-f-fee'), '约 ₱250 / 人，场地费')
expect(await host.isChecked(tid('meetup-f-feed')), 'also in the feed to begin with')
await host.fill(tid('meetup-f-words'), '周六下午来打球')
await shot(host, 'hz-02-form-3')
await host.click(tid('meetup-f-publish'))
await host.waitForSelector(tid('meetup-notes'))
await host.click(tid('meetup-notes-ok'))
await host.waitForURL(u => /^\/events\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(host.url()).pathname.split('/')[2]
await host.waitForSelector(tid('meetup-page'))
expect((await host.innerText(tid('meetup-title'))).includes(title), 'its page')
expect((await host.innerText(tid('meetup-phase'))).includes('审核中'), 'a new account\'s meetup waits for the platform')
expect(await host.locator(tid('meetup-manage')).count() === 1, 'its host manages it')
await shot(host, 'hz-03-page-review')
step(`three steps (a place on the map, at least 3, AA in words, in the feed too), 发起人须知 once; ${code} waits for the platform`)

// ---- the platform's tab 活动 lets it out from the queue ----
await admin.goto(BASE + '/admin/community/meetups')
const row = admin.locator(`${tid('cyh-row')}[data-code="${code}"]`)
await row.waitFor()
await row.click()
await admin.waitForSelector(tid('cyh-detail'))
expect((await admin.innerText(tid('cyh-host'))).includes(`阿杰${stamp}`), 'the host on the tab')
await shot(admin, 'hz-04-admin-tab')
const caseHref = await admin.getAttribute(tid('cyh-case'), 'href')
const caseID = Number(new URL(BASE + caseHref).searchParams.get('case'))
expect(caseID > 0, `its post's case: ${caseHref}`)
await api(admin, 'POST', `/admin/community/cases/${caseID}/decide`, { decision: 'keep' })
await host.reload()
await host.waitForSelector(tid('meetup-page'))
expect(!(await host.innerText(tid('meetup-phase')).catch(() => '')).includes('审核中'), 'let out')
step('the platform\'s 活动 tab lists it with its host and sends it to its post\'s case, which lets it out')

// ---- a friend finds it in the channel and signs up ----
const ann = await open()
await ann.goto(BASE + '/events')
await toMakati(ann, makati.id)
const item = ann.locator(`${tid('meetup-item')}[data-code="${code}"]`)
await item.waitFor()
await shot(ann, 'hz-05-channel-list')
await item.click()
await ann.waitForSelector(tid('meetup-page'))
expect((await ann.innerText(tid('meetup-count'))).includes('1/6'), 'its host counts')
// signing up stays at the end of the page, not floating over it (docs/MEETUP_DESIGN.md §20.11)
expect(await ann.evaluate(() => {
  scrollTo(0, 0)
  const acts = document.querySelector('[data-testid=meetup-acts]'), cards = [...document.querySelectorAll('[data-testid=meetup-page] > .card')]
  return acts.getBoundingClientRect().top >= Math.max(...cards.map(c => c.getBoundingClientRect().bottom))
}), 'signing up comes after the last card')
await ann.click(tid('meetup-join'))
await signIn(ann)
await ann.waitForURL(u => u.pathname === `/events/${code}`)
await ann.waitForSelector(tid('meetup-join-sheet'))
await ann.click(tid('meetup-plus-add'))
await ann.check(tid('meetup-promise'))
await shot(ann, 'hz-06-join-sheet')
await ann.click(tid('meetup-join-go'))
// the community's first words, in the sheet, the first time; then the sign-up goes on
await ann.waitForSelector(tid('meetup-gate'))
await ann.fill(tid('gate-nickname'), `小安${stamp}`)
await ann.check(tid('gate-age'))
await ann.check(tid('gate-rules'))
await ann.click(tid('gate-go'))
await ann.waitForSelector(tid('meetup-mine'))
expect((await ann.innerText(tid('meetup-count'))).includes('3/6'), 'the host, she and her friend')
expect((await ann.innerText(tid('meetup-mine'))).includes('1 个朋友'), 'she brings a friend')
await shot(ann, 'hz-07-going')
step('a friend finds it in the channel and signs up with a friend from its page (signing in on the way): 3/6')

// ---- the host's 管理: 就这些人，去！ ----
await host.goto(`${BASE}/events/${code}/manage`)
await host.waitForSelector(tid('meetup-manage-page'))
await host.locator(tid('meetup-people-list'), { hasText: `小安${stamp}` }).waitFor()
await shot(host, 'hz-08-manage')
await host.click(tid('meetup-go'))
await host.waitForSelector(tid('meetup-note'))
await ann.reload()
await ann.waitForSelector(tid('meetup-page'))
expect((await ann.innerText(tid('meetup-progress'))).includes('已成行'), 'on')
expect((await ann.innerText(tid('meetup-when'))).includes('15:00'), 'at the time typed, on Manila\'s clock')
await ann.goto(BASE + '/messages/notices')
await ann.locator(tid('msg'), { hasText: `人凑齐了：${title}` }).waitFor()
await shot(ann, 'hz-09-told')
step('the host\'s 管理 lists her; 就这些人，去！ makes it on, and she reads 人凑齐了 in her messages')

// ---- the feed's post is the meetup's card; 我的活动 ----
await ann.goto(BASE + '/plaza')
await ann.waitForSelector(tid('plaza'))
await ann.click('[data-tab=new]')
const card = ann.locator(`${tid('card-meetup')}[data-code="${code}"]`)
await card.waitFor()
await shot(ann, 'hz-10-feed-card')
await card.click()
await ann.waitForURL(u => u.pathname === `/events/${code}`)
await ann.goto(BASE + '/me/events')
await ann.locator(`${tid('my-meetups-list')} ${tid('meetup-item')}[data-code="${code}"]`).waitFor()
await shot(ann, 'hz-11-my-events')
step('its post in the feed is the meetup\'s card, which opens its page; 我的活动 has it under 要参加')

// ---- 返回 on a computer (docs/POST_PAGE_DESIGN.md §10): the list as it was, with what one did on the page ----
await ann.setViewportSize({ width: 1440, height: 900 })
await ann.goto(BASE + '/events')
await ann.waitForSelector(tid('meetups-home'))
await ann.click('[data-sort=rec]')
await ann.waitForSelector('[data-sort=rec].on')
const tile = ann.locator(`${tid('meetup-item')}[data-code="${code}"]`)
await tile.locator(tid('meetup-item-mine')).waitFor()
expect((await tile.innerText()).includes('3/6'), `three of six: ${await tile.innerText()}`)
await backKept(ann, { card: tile, over: 'meetup-page', shot: () => shot(ann, 'hz-13-pc-back'), do: async () => {
  await ann.click(tid('meetup-leave'))
  await ann.waitForFunction(() => document.querySelector('[data-testid=meetup-count]')?.textContent.includes('1/6'))
} })
expect((await tile.innerText()).includes('1/6'), `she left on its page, and its card says so: ${await tile.innerText()}`)
expect(await ann.locator('[data-sort=rec].on').count() === 1, 'the order chosen is kept')
await backKept(ann, { card: tile, over: 'meetup-page', home: '/events' })
step('返回 on a computer leads back to the channel as it was, the card as her leaving made it; opened by a link, to the channel')

// ---- called off with a reason ----
await host.goto(`${BASE}/events/${code}/manage`)
await host.click(tid('meetup-cancel'))
await host.waitForSelector(tid('meetup-cancel-sheet'))
await host.fill(tid('meetup-cancel-why'), '那天场地维修')
await host.click(tid('meetup-cancel-go'))
await host.waitForURL(u => u.pathname === `/events/${code}`)
await ann.goto(`${BASE}/events/${code}`)
await ann.waitForSelector(tid('meetup-ended'))
expect((await ann.innerText(tid('meetup-ended'))).includes('那天场地维修'), 'why it was called off')
step('called off with a reason: the friend\'s page says why')

// ---- the channel on a computer ----
const wide = await open({ width: 1440, height: 900 })
await wide.goto(BASE + '/events')
await toMakati(wide, makati.id)
await shot(wide, 'hz-12-channel-pc')
step('the channel on a computer')

if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
