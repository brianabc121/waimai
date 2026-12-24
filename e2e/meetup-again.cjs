// 活动召集 again and its group, in a real browser (docs/MEETUP_DESIGN.md
// §20.4, 第二批②): a meetup in Makati held every week for two weeks with its
// group; one signs up into the group, another signs up but not into it; the
// host's 管理 skips the next week and takes it back. After its end the clock
// opens the second week by itself; the host keeps the group and the one in it
// stays. From 管理 the host holds it again, only its time changed; the one who
// went is told, and says no more of this host's.
// Times are moved in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-again.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
if (!process.env.DATABASE_URL) throw new Error('meetup-again.cjs moves the meetup\'s times: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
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
// the clock runs every few seconds: wait for what it does
async function until(what, f, ms = 40000) {
  const end = Date.now() + ms
  for (;;) {
    const v = await f()
    if (v) return v
    if (Date.now() > end) throw new Error(`waited for ${what}`)
    await new Promise(r => setTimeout(r, 1000))
  }
}
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
}
async function firstWords(page, name) {
  await page.waitForSelector(tid('meetup-gate'))
  await page.fill(tid('gate-nickname'), name)
  await page.check(tid('gate-age'))
  await page.check(tid('gate-rules'))
  await page.click(tid('gate-go'))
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

// ---- every week for two weeks, with its group ----
const host = await open()
await host.goto(BASE + '/events/new')
await signIn(host)
await firstWords(host, `阿杰${stamp}`)
await host.waitForSelector(tid('meetup-form'))
const title = `周日羽毛球 ${stamp}`
const m = await api(host, 'POST', '/customer/meetups', { title, category: 'sport', intro: '每周日早上一起打球，新手也欢迎。',
  starts_at: new Date(Date.now() + 30 * 3600e3).toISOString(), place_kind: 'public', place_name: '罗哈斯公园球场',
  at: [MAKATI.latitude + 0.002, MAKATI.longitude], max_people: 8, fee_kind: 'free', notes_ok: true, group: true, weeks: 2 })
sql(`UPDATE posts SET status = 'published' WHERE meetup_id = ${m.id}`)
// a new account has one meetup open at a time; this host has been here a while
sql(`UPDATE customers SET created_at = now() - interval '30 days' WHERE id = (SELECT customer_id FROM meetups WHERE id = ${m.id})`)
await host.goto(`${BASE}/events/${m.code}`)
expect((await host.innerText(tid('meetup-series'))).includes('第 1/2 场'), 'the first of two weeks')
await host.waitForSelector(tid('meetup-group'))
await shot(host, 'hz-22-series-group')

// ann signs up into the group, bob signs up but not into it
const people = {}
for (const who of ['小安', '小博']) {
  const p = await open()
  await p.goto(`${BASE}/events/${m.code}`)
  // its group is there to join first (MEETUP_GROUP_DESIGN HZ78); signing up puts one in it
  await p.waitForSelector(`${tid('meetup-pre')}[data-state=open]`)
  await p.click(tid('meetup-join'))
  await signIn(p)
  await p.waitForSelector(tid('meetup-join-sheet'))
  await p.check(tid('meetup-promise'))
  expect(await p.isChecked(tid('meetup-join-group')), 'into the group unless one says no')
  if (who === '小博') await p.uncheck(tid('meetup-join-group'))
  else await shot(p, 'hz-23-join-group')
  await p.click(tid('meetup-join-go'))
  await firstWords(p, `${who}${stamp}`)
  await p.waitForSelector(tid('meetup-mine'))
  people[who] = p
}
const { 小安: ann, 小博: bob } = people
await ann.click(tid('meetup-group'))
await ann.waitForSelector(`${tid('gc-meetup')}[data-state=live]`)
expect((await ann.innerText(tid('gc-meetup'))).includes(title), 'the group says its meetup')
await shot(ann, 'hz-24-group-bar')
expect(!(await bob.locator(tid('meetup-group')).count()) && !(await bob.locator(tid('meetup-group-note')).count()), 'bob is not in the group')
step('every week for two weeks with its group; one signs up into the group, the other not')

// ---- 管理: the next week skipped and taken back ----
await host.goto(`${BASE}/events/${m.code}/manage`)
await host.waitForSelector(`${tid('meetup-group-card')}[data-on=true]`)
await host.click(tid('meetup-skip'))
await host.waitForSelector(`${tid('meetup-series-next')}[data-skipped=true]`)
await host.locator(tid('meetup-series-card')).scrollIntoViewIfNeeded()
await shot(host, 'hz-25-manage-series')
await host.click(tid('meetup-unskip'))
await host.waitForSelector(`${tid('meetup-series-next')}[data-skipped=false]`)
step('the host\'s 管理 skips the next week and takes it back')

// ---- after its end: the second week opens by itself; the group is kept ----
sql(`UPDATE meetups SET starts_at = now() - interval '3 hours', ends_at = now() - interval '1 hour', closes_at = now() - interval '4 hours',
  told = array_append(told, 'closed'), status = 'on' WHERE id=${m.id}`)
const done = await until('the second week', async () => {
  const p = await api(host, 'GET', `/meetups/${m.code}`)
  return p.phase === 'done' && p.series && !p.series.next ? p : null
})
expect(done.series.no === 1 && done.series.weeks === 2, 'the series is through')
const made = await until('the host told of it', async () =>
  (await api(host, 'GET', '/customer/messages')).messages.find(x => x.key === 'meetup.series_made'))
expect(made.link !== `/events/${m.code}`, 'the second week is its own meetup')
await host.goto(`${BASE}/groups/${done.group_id}`)
await host.click(tid('gc-meetup-keep'))
await host.waitForSelector(`${tid('gc-meetup')}[data-state=keep]`)
await shot(host, 'hz-26-keep-host')
await ann.goto(`${BASE}/groups/${done.group_id}`)
await ann.waitForSelector(tid('gc-meetup-stay'))
await shot(ann, 'hz-27-keep-ask')
await ann.click(tid('gc-meetup-stay'))
await ann.waitForSelector(tid('gc-meetup-staying'))
step('after its end the clock opens the second week; the host keeps the group and the one in it stays')

// ---- 再办一次 from 管理: only its time changed ----
await host.goto(`${BASE}/events/${m.code}/manage`)
await host.click(tid('meetup-again'))
await host.waitForSelector(tid('meetup-form-again'))
expect(await host.inputValue(tid('meetup-f-title')) === title, 'filled in from last time')
await shot(host, 'hz-28-again-form')
await host.click(tid('meetup-f-next'))
const when = await host.evaluate(() => {
  const d = new Date(Date.now() + 3 * 86400e3), p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T10:00`
})
await host.fill(tid('meetup-f-starts'), when)
await host.click(tid('meetup-f-next'))
await host.click(tid('meetup-f-publish'))
await host.waitForURL(u => /^\/events\/[A-Z0-9]{8}$/.test(u.pathname) && u.pathname !== `/events/${m.code}`)
const again = host.url().split('/events/')[1]
const am = await api(host, 'GET', `/meetups/${again}`)
expect(am.title === title && am.place_name === '罗哈斯公园球场' && am.group_on, 'held again as it was, with its group')
sql(`UPDATE posts SET status = 'published' WHERE meetup_id = ${am.id}`)
// the one who went hears of it, and says no more of this host's
const told = await until('ann told', async () =>
  (await api(ann, 'GET', '/customer/messages')).messages.find(x => x.key === 'meetup.again' && x.link === `/events/${again}`))
expect(told.args.host === `阿杰${stamp}`, `who holds it: ${JSON.stringify(told.args)}`)
await ann.goto(`${BASE}/events/${again}`)
await ann.waitForSelector(tid('meetup-again-tell'))
expect(await ann.isChecked(`${tid('meetup-again-tell')} input`), 'told unless she says no')
await ann.locator(tid('meetup-again-tell')).scrollIntoViewIfNeeded()
await shot(ann, 'hz-29-again-tell')
await ann.uncheck(`${tid('meetup-again-tell')} input`)
await until('no more', async () => (await api(ann, 'GET', `/meetups/${again}`)).again_off === true, 10000)
step('the host holds it again from 管理, only its time changed; the one who went is told and says no more of this host\'s')

if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup-again: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
