// 活动召集, the pages where things go another way (review d70f746 F20):
// 各国开关 opened by its address shows the countries, and a switch that was
// not saved goes back; a meetup for those with its link gets a new link and
// 管理 goes on at its new address; its host, kept from hosting since and
// fifty minutes before it starts, still changes it; words that may upset are
// sent all the same; the platform's age of 18 is what the first words ask;
// 感兴趣 of one not signed in is there on coming back; 往期 drops 明天; the
// code of the minute, unread, is not asked for every second; a store's
// meetup of its second brand is copied with its coupon and goods, and two
// going are enough for 就这些人，去！; one not taken by the feed says so.
// Usage: BASE_URL=http://localhost:8080 node e2e/meetup-edges.cjs   (needs seed data, OTP_DEV_ECHO=true and DATABASE_URL)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 1, geolocation: MAKATI, permissions: ['geolocation'] })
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
const letters = String(stamp).replace(/\d/g, d => 'abcdefghij'[d])
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': `e2e-${Date.now()}-${Math.random()}` } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function login(page, user) {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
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

// ---- the platform ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false })
const numbers = await api(admin, 'GET', '/admin/community/meetup-rules')
if (!(await api(admin, 'GET', '/admin/community/meetup-countries')).countries.length) await api(admin, 'PUT', '/admin/community/meetup-countries', { country_code: 'PH', mode: 'open' })

await admin.goto(BASE + '/admin/community/meetups?tab=countries')
const cc = admin.locator(tid('cyh-country-row')).first()
await cc.waitFor()
const was = await cc.locator(tid('cyh-mode')).inputValue(), other = was === 'off' ? 'open' : 'off'
await admin.route('**/admin/community/meetup-countries', r => r.request().method() === 'PUT' ? r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":{"code":"INTERNAL","message":"down"}}' }) : r.continue())
await cc.locator(tid('cyh-mode')).selectOption(other)
await admin.waitForSelector(`${tid('cyh-note')}.bad`)
expect(await cc.locator(tid('cyh-mode')).inputValue() === was, 'a switch not saved goes back to what is kept')
await admin.unroute('**/admin/community/meetup-countries')
step('各国开关 opened by its address has the countries; one not saved goes back, and the note is red')

// ---- the host: a new link, kept from hosting, soon to start ----
const host = await open()
await host.goto(BASE + '/events/new')
await signIn(host)
await firstWords(host, `阿杰${stamp}`)
await host.waitForSelector(tid('meetup-form'))
const start = (title, more = {}) => api(host, 'POST', '/customer/meetups', { title, category: 'sport', intro: '周日早上一起打球，新手也欢迎。',
  starts_at: new Date(Date.now() + 30 * 3600e3).toISOString(), place_kind: 'public', place_name: '罗哈斯公园球场',
  at: [MAKATI.latitude + 0.002, MAKATI.longitude], max_people: 6, fee_kind: 'free', notes_ok: true, ...more })
sql(`UPDATE customers SET created_at = now() - interval '90 days' WHERE nickname='阿杰${stamp}'`)
const title = `公园羽毛球 ${stamp}`
const m = await start(title, { audience: 'link' })
sql(`UPDATE posts SET status = 'published' WHERE meetup_id = ${m.id}`)
await host.goto(`${BASE}/events/${m.code}/manage`)
await host.click(tid('meetup-relink'))
await host.waitForURL(u => /^\/events\/[A-Z0-9]{8}\/manage$/.test(u.pathname) && !u.pathname.includes(m.code))
const code = new URL(host.url()).pathname.split('/')[2]
await host.waitForSelector(`${tid('meetup-manage-page')} a[href="/events/${code}"]`)
expect(await host.locator('.banner.bad').count() === 0, 'managed on at its new address')
step('a new link: 管理 goes on at the new address')

await api(admin, 'POST', `/admin/community/meetups/${m.id}/block-host`, { days: -1, note: 'e2e' })
sql(`UPDATE meetups SET starts_at = date_trunc('minute', now() + interval '50 minutes'), ends_at = date_trunc('minute', now() + interval '170 minutes'),
  closes_at = date_trunc('minute', now() + interval '20 minutes') WHERE id=${m.id}`)
await host.goto(BASE + '/events/new')
await host.waitForSelector(tid('meetup-form-blocked'))
expect(!/9999/.test(await host.innerText(tid('meetup-form-blocked'))), 'for good is not a day of the year 9999')
await host.goto(`${BASE}/events/${code}/edit`)
await host.waitForSelector(tid('meetup-form'))
await host.waitForFunction(([s, v]) => document.querySelector(s)?.value === v, [tid('meetup-f-title'), title])
await host.click(tid('meetup-f-next'))
await host.fill(tid('meetup-f-max'), '7')
await host.click(tid('meetup-f-next'))
await host.click(tid('meetup-f-publish'))
await host.waitForURL(u => u.pathname === `/events/${code}`)
await host.locator(tid('meetup-count'), { hasText: '/7' }).waitFor()
step('kept from hosting and fifty minutes before it starts, the host still changes it')
// its state on the platform's tab, opened by its number while the list shows another tab
await admin.goto(`${BASE}/admin/community/meetups?tab=reported&id=${m.id}`)
await admin.waitForSelector(tid('cyh-unblock'))
await admin.click(tid('cyh-unblock'))
await admin.waitForSelector(tid('cyh-block30'))
step('the platform opens a meetup not in its list and lifts the pause')

// ---- words that may upset ----
const rude = `笨${letters}`
await api(admin, 'POST', '/admin/community/words', { words: rude, kind: 'rude', rule: 2 })
await host.goto(`${BASE}/events/${code}/edit`)
await host.waitForFunction(([s, v]) => document.querySelector(s)?.value === v, [tid('meetup-f-title'), title])
await host.fill(tid('meetup-f-intro'), `${rude}也可以来打球，一起玩。`)
await host.click(tid('meetup-f-next'))
await host.click(tid('meetup-f-next'))
await host.click(tid('meetup-f-publish'))
await host.locator(tid('meetup-form-error'), { hasText: '不舒服' }).waitFor()
await shot(host, 'hz-60-kindness')
await host.click(tid('meetup-f-anyway'))
await host.waitForURL(u => u.pathname === `/events/${code}`)
step('words that may upset are asked about once, and sent all the same')

// ---- the age asked, 感兴趣 on coming back ----
const pub = await start(`周末桌游 ${stamp}`, { category: 'hobby' })
sql(`UPDATE posts SET status = 'published' WHERE meetup_id = ${pub.id}`)
await api(admin, 'PUT', '/admin/community/meetup-rules', { ...numbers, age_min: 18 })
const ann = await open()
await ann.goto(`${BASE}/events/${pub.code}`)
await ann.click(tid('meetup-interest'))
await signIn(ann)
await ann.locator(`${tid('meetup-page')}[data-mine=interested]`).waitFor()
expect(await ann.locator(tid('meetup-join-sheet')).count() === 0, '感兴趣 is not signing up')
await ann.click(tid('meetup-join'))
await ann.check(tid('meetup-promise'))
await ann.click(tid('meetup-join-go'))
await ann.locator(tid('meetup-gate'), { hasText: '年满 18 岁' }).waitFor()
await firstWords(ann, `小安${stamp}`)
await ann.waitForSelector(tid('meetup-mine'))
await api(admin, 'PUT', '/admin/community/meetup-rules', numbers)
step('感兴趣 is there on coming back from signing in; the platform\'s 18 is what the first words ask, and she is going')

// ---- 往期 ----
await ann.goto(BASE + '/events')
await ann.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=meetups-list]'))
if (await ann.locator(tid('plaza-cities')).count()) await ann.click(`${tid('city')}[data-id="${makati.id}"]`)
await ann.click(`${tid('meetups-days')} [data-day=tomorrow]`)
const [past] = await Promise.all([ann.waitForRequest(r => /\/api\/v1\/meetups\?/.test(r.url()) && /past=1/.test(r.url())), ann.click(tid('meetups-past'))])
expect(!/day=/.test(past.url()), `往期 asks for no day to come: ${past.url()}`)
expect(await ann.locator(`${tid('meetups-days')} [data-day=tomorrow]`).count() === 0, 'and shows none')
step('往期 drops 明天')

// ---- the code of the minute, unread ----
sql(`UPDATE meetups SET checkin = true, starts_at = now() + interval '30 minutes', ends_at = now() + interval '150 minutes', closes_at = now() - interval '30 minutes',
  told = array_append(told, 'closed'), status = 'on' WHERE id=${pub.id}`)
await host.goto(`${BASE}/events/${pub.code}/manage`)
let asks = 0
await host.route('**/checkin-code', r => { asks++; return r.abort() })
await host.click(tid('meetup-checkin-open'))
await host.waitForSelector(`${tid('meetup-checkin')} .banner.bad`)
await host.waitForTimeout(4000)
expect(asks <= 2, `the code asked for ${asks} times in four seconds with no signal`)
await host.unroute('**/checkin-code')
await host.waitForSelector(tid('meetup-checkin-qr'), { timeout: 15000 })
step('with no signal the code is asked for again after ten seconds, not every second')

// ---- a store of two brands ----
const owner = await open({ width: 1440, height: 1200 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
let brands = (await api(owner, 'GET', `/merchant/branches/${bid}/brands`)).brands.filter(b => b.status === 'active')
if (brands.length < 2) {
  await api(owner, 'POST', `/merchant/branches/${bid}/brands`, { name: `二号品牌 ${letters}`, code: 'Q' + letters.slice(0, 2).toUpperCase(), delivery: true, mall_visible: true })
  brands = (await api(owner, 'GET', `/merchant/branches/${bid}/brands`)).brands.filter(b => b.status === 'active')
}
const second = brands.find(b => !b.is_main)
await api(owner, 'POST', `/merchant/branches/${bid}/coupons/batches`, { name: `二牌券 ${letters}`, kind: 'store_threshold', value: 5000, threshold: 30000, valid_days: 7, brand_id: second.id })
const picks = await api(owner, 'GET', `/merchant/branches/${bid}/meetup-picks?brand=${second.id}`)
expect(picks.batches.length > 0, 'a coupon of the second brand')
// two goods of the store sold under it too
const goods = sql(`SELECT id FROM menu_items WHERE branch_id=${bid} AND delivery_available ORDER BY id LIMIT 2`).split('\n').map(Number)
sql(`INSERT INTO brand_items (brand_id, item_id) SELECT ${second.id}, unnest(ARRAY[${goods}]::bigint[]) ON CONFLICT DO NOTHING`)
const sm = await api(owner, 'POST', `/merchant/branches/${bid}/meetups`, { title: `二牌试吃会 ${letters}`, category: 'store', intro: '来尝尝新品。', brand_id: second.id,
  starts_at: new Date(Date.now() + 30 * 3600e3).toISOString(), minutes: 120, place_kind: 'store', max_people: 20, min_people: 6, close_minutes: 120, fee_kind: 'free', audience: 'public',
  coupon_batch: picks.batches[0].id, items: goods, checkin: true, notes_ok: true })
await owner.goto(`${BASE}/merchant/meetups/new?copy=${sm.id}`)
await owner.waitForSelector(tid('smf-copy-note'))
await owner.waitForSelector(tid('smf-item'))
await owner.waitForTimeout(600)
expect(await owner.locator(tid('smf-item')).count() === goods.length, 'the goods are copied')
expect(await owner.isChecked(tid('smf-coupon-on')) && Number(await owner.inputValue(tid('smf-coupon'))) === picks.batches[0].id, 'and the coupon at check-in')
await shot(owner, 'hz-61-copy-second-brand')
step('a meetup of the second brand is copied with its coupon and goods')

// two going are enough for a store, and the feed that did not take it says so
const people = sql(`SELECT id FROM customers WHERE nickname IN ('阿杰${stamp}', '小安${stamp}')`).split('\n')
for (const c of people) sql(`INSERT INTO meetup_people (meetup_id, customer_id, status) VALUES (${sm.id}, ${c}, 'going')`)
sql(`UPDATE meetups SET going = 2 WHERE id=${sm.id}`)
await api(admin, 'PUT', '/admin/community/meetup-rules', { ...numbers, store_posts_day: 1 })
// the store's day in the feed as the server counts it: its own time, from the
// platform's hour (plazaDaySQL, 10 by default), so from midnight to ten it is still yesterday
sql(`UPDATE posts p SET plaza = 'in', plaza_day = (now() AT TIME ZONE coalesce(nullif(b.timezone, ''), 'UTC')
  - make_interval(hours => coalesce((SELECT (rules->>'plaza_day_hour')::int FROM community_settings), 10)))::date
  FROM branches b WHERE b.id = p.branch_id AND p.meetup_id=${sm.id}`)
const third = await api(owner, 'POST', `/merchant/branches/${bid}/meetups`, { title: `二牌品酒会 ${letters}`, category: 'store', intro: '来喝一杯。', brand_id: second.id,
  starts_at: new Date(Date.now() + 40 * 3600e3).toISOString(), minutes: 120, place_kind: 'store', max_people: 20, close_minutes: 120, fee_kind: 'free', audience: 'public', notes_ok: true })
await owner.goto(`${BASE}/merchant/meetups/${third.id}`)
await owner.click(tid('sm-feed'))
await owner.locator(`${tid('sm-note')}.bad`, { hasText: '没有发到动态' }).waitFor()
expect(await owner.locator(tid('sm-in-feed')).count() === 0, 'it is not in the feed')
await api(admin, 'PUT', '/admin/community/meetup-rules', numbers)
await owner.goto(`${BASE}/merchant/meetups/${sm.id}`)
await owner.click(tid('sm-go'))
await owner.locator(tid('sm-note'), { hasText: '已成行' }).waitFor()
step('the feed that took no more says so; two going make a store\'s meetup on')
// held again, it needs the six it was set to, not "none" as the two left it (review 1184f67 B46…-1)
await owner.goto(`${BASE}/merchant/meetups/new?copy=${sm.id}`)
await owner.waitForSelector(tid('smf-copy-note'))
await owner.waitForTimeout(600)
expect(await owner.isChecked(tid('smf-min-on')) && await owner.inputValue(tid('smf-min')) === '6', 'the fewest of the one copied')
step('copied after it went on with two, it still needs the six it was set to')

// ---- as it was ----
if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
for (const w of (await api(admin, 'GET', '/admin/community/words?kind=rude')).words.filter(w => w.word === rude)) await api(admin, 'DELETE', `/admin/community/words/${w.id}`)
sql(`UPDATE brands SET status = 'disabled' WHERE id=${second.id}`)
for (const x of [sm.id, third.id]) await api(owner, 'POST', `/merchant/branches/${bid}/meetups/${x}/cancel`, { note: 'e2e' })
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup-edges: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
