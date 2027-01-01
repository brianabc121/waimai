// 活动召集 on the map and for search engines, in a real browser
// (docs/MEETUP_DESIGN.md §20.5, 第二批③): two meetups in Makati, one at a
// park and one at someone's home. On a phone the channel's 地图 shows the
// park's pin and only an area for the home, a tap shows the card; on a
// computer the city's own address /events/ph/makati shows the cards without
// the map (brian 2026-12-29: no map until asked for) and 地图 at the second
// row's end puts it beside the list. Read without scripts, the park's page carries schema.org Event and
// is in the sitemap; the home's says noindex and is not.
// Posts are let out in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-map.cjs   (seed data, OTP_DEV_ECHO=true, SEO_NOINDEX=false, GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
if (!process.env.DATABASE_URL) throw new Error('meetup-map.cjs lets the posts out: it needs DATABASE_URL')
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
await admin.close()

// ---- two hosts: a park (free), a home ----
const word = `看地图${stamp}`
async function host(name, m) {
  const p = await open()
  await p.goto(BASE + '/events/new')
  await signIn(p)
  await firstWords(p, `${name}${stamp}`)
  await p.waitForSelector(tid('meetup-form'))
  const made = await api(p, 'POST', '/customer/meetups', { category: 'outdoor', intro: `周末一起走走，${word}。`,
    starts_at: new Date(Date.now() + 40 * 3600e3).toISOString(), max_people: 8, fee_kind: 'free', notes_ok: true, ...m })
  // as the platform's pass does: out, no longer held
  sql(`UPDATE posts SET status = 'published', held = false WHERE meetup_id = ${made.id}`)
  await p.close()
  return made
}
const park = await host('阿杰', { title: `罗哈斯公园健走 ${word}`, place_kind: 'public', place_name: '罗哈斯公园南门',
  at: [MAKATI.latitude + 0.02, MAKATI.longitude] })
const home = await host('小美', { title: `家里手作下午 ${word}`, place_kind: 'private', place_name: '我家', place_line: 'Unit 8C, 12 Jupiter St',
  at: [MAKATI.latitude, MAKATI.longitude + 0.03] })

// ---- a phone: 地图 at the corner, the park's pin, the home only an area ----
const v = await open()
await v.goto(BASE + '/events')
await v.waitForSelector(tid('meetups-list'))
await v.fill(tid('meetups-search'), word)
await v.press(tid('meetups-search'), 'Enter')
await v.waitForSelector(`${tid('meetup-item')}[data-code="${park.code}"]`)
await v.click(tid('meetups-map-toggle'))
await v.waitForSelector(`${tid('meetup-pin')}[data-code="${park.code}"]`)
await v.waitForSelector(`${tid('meetup-area')}[data-code="${home.code}"]`)
expect(!(await v.locator(`${tid('meetup-pin')}[data-code="${home.code}"]`).count()), 'a home is never a pin')
expect(!(await v.locator(tid('meetups-list')).isVisible()), 'the map in place of the list')
await v.waitForSelector(tid('meetups-map-area-note'))
await shot(v, 'hz-30-map-phone')
await v.click(`${tid('meetup-pin')}[data-code="${park.code}"]`)
await v.waitForSelector(`${tid('meetups-map-card')} ${tid('meetup-item')}[data-code="${park.code}"]`)
await shot(v, 'hz-31-map-card')
await v.click(tid('meetups-map-close'))
await v.click(`${tid('meetup-area')}[data-code="${home.code}"]`)
const card = await v.innerText(tid('meetups-map-card'))
expect(card.includes('家里手作下午') && !card.includes('Jupiter') && !card.includes('我家'), 'the home\'s card: no address: ' + card)
await v.click(tid('meetups-map-toggle'))
await v.waitForSelector(tid('meetups-list'))
step('a phone\'s 地图: the park\'s pin and card, the home only an area')

// a pin whose card does not come says so and is tried again; one over since says that (review 1184f67 F20…-8)
const far = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN', timezoneId: 'Asia/Manila', serviceWorkers: 'block', geolocation: MAKATI, permissions: ['geolocation'] })
const w = await far.newPage()
let how = 'down'
await w.route(u => u.pathname.endsWith('/api/v1/meetups'), async r => {
  const q = new URL(r.request().url()).searchParams
  if (q.get('codes')) return how === 'down' ? r.abort() : how === 'over' ? r.fulfill({ json: { meetups: [] } }) : r.continue()
  if (q.get('map')) return r.continue()
  // the list has them on a later page
  const res = await r.fetch(), body = await res.json()
  return r.fulfill({ response: res, json: { ...body, meetups: (body.meetups ?? []).filter(m => m.code !== park.code) } })
})
await w.goto(BASE + '/events')
await w.waitForSelector(tid('meetups-search'))
await w.fill(tid('meetups-search'), word)
await w.press(tid('meetups-search'), 'Enter')
await w.click(tid('meetups-map-toggle'))
const pin = `${tid('meetup-pin')}[data-code="${park.code}"]`
await w.click(pin)
await w.waitForSelector(`${tid('meetups-map-said')} ${tid('meetups-map-retry')}`)
await shot(w, 'hz-34-map-no-card')
how = ''
await w.click(tid('meetups-map-retry'))
await w.waitForSelector(`${tid('meetups-map-card')} ${tid('meetup-item')}[data-code="${park.code}"]`)
await w.click(tid('meetups-map-close'))
how = 'over'
await w.click(pin)
await w.locator(tid('meetups-map-said'), { hasText: '已结束' }).waitFor()
expect(!(await w.locator(tid('meetups-map-retry')).count()), 'nothing to try again')
await far.close()
step('a pin whose card does not come says so, and brings it when tried again')

// ---- a computer: the city's own address, no map until 地图, then beside the list ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + `/events/ph/${makati.slug}`)
await pc.waitForSelector(tid('meetups-list'))
expect((await pc.innerText(tid('meetups-loc'))).includes('Makati'), 'the address names Makati')
await pc.fill(tid('meetups-search'), word)
await pc.press(tid('meetups-search'), 'Enter')
await pc.waitForSelector(`${tid('meetup-item')}[data-code="${park.code}"]`)
expect(!(await pc.locator(tid('meetups-map')).count()), 'no map on a computer until asked for')
await shot(pc, 'hz-32-list-pc')
await pc.click(tid('meetups-map-toggle'))
await pc.waitForSelector(`${tid('meetup-pin')}[data-code="${park.code}"]`)
expect(await pc.locator(tid('meetups-list')).isVisible(), 'the list stays beside the map')
await pc.hover(`${tid('meetup-item')}[data-code="${park.code}"]`)
await shot(pc, 'hz-33-map-pc')
await pc.click(tid('meetups-map-toggle'))
await pc.waitForSelector(tid('meetups-map'), { state: 'detached' })
// its card says both what the reader is to it and that it takes no more sign-ups (brian 2027-01-01, review 1184f67 F20…-7)
const both = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', timezoneId: 'Asia/Manila', serviceWorkers: 'block', geolocation: MAKATI, permissions: ['geolocation'] })
const pb = await both.newPage()
await pb.route(u => u.pathname.endsWith('/api/v1/meetups'), async r => {
  const res = await r.fetch(), body = await res.json()
  return r.fulfill({ response: res, json: { ...body, meetups: (body.meetups ?? []).map(m => m.code === park.code ? { ...m, mine: 'interested', phase: 'closed' } : m) } })
})
await pb.goto(BASE + `/events/ph/${makati.slug}`)
const tile = pb.locator(`${tid('meetup-item')}[data-code="${park.code}"]`)
await tile.locator(tid('meetup-item-mine')).waitFor()
const says = [await tile.locator(tid('meetup-item-mine')).innerText(), await tile.locator(tid('meetup-item-badge')).innerText()]
expect(says[0].includes('感兴趣') && says[1].includes('截止'), 'both on the card: ' + says)
await shot(pb, 'hz-35-both-pc')
await both.close()
step('a computer: /events/ph/makati without the map, 地图 puts it beside the list and takes it away')

// ---- read without scripts: Event for the park, noindex for the home ----
const read = async (path) => (await fetch(BASE + path)).text()
const parkHTML = await read(`/events/${park.code}`)
const ld = parkHTML.match(/<script type="application\/ld\+json"[^>]*>([\s\S]*?)<\/script>/)
expect(ld, 'the park\'s page has structured data')
const ev = JSON.parse(ld[1])['@graph'].find(x => x['@type'] === 'Event')
expect(ev && ev.name.includes('罗哈斯公园健走') && ev.location.name === '罗哈斯公园南门' && ev.offers.price === '0' && ev.eventStatus.endsWith('EventScheduled'),
  'the park\'s Event: ' + JSON.stringify(ev))
expect(!/<meta name="robots" content="noindex/.test(parkHTML) && parkHTML.includes('罗哈斯公园健走'), 'the park\'s page is given to search engines')
const homeHTML = await read(`/events/${home.code}`)
expect(/<meta name="robots" content="noindex/.test(homeHTML) && !homeHTML.includes('application/ld+json') && !homeHTML.includes('Jupiter'), 'the home\'s page is noindex')
const cityHTML = await read(`/events/ph/${makati.slug}`)
expect(cityHTML.includes(`/events/${park.code}"`) && !cityHTML.includes(`/events/${home.code}"`), 'the city\'s page lists the park, not the home')
const map = await read('/sitemap-events.xml')
expect(map.includes(`/events/${park.code}</loc>`) && !map.includes(`/events/${home.code}</loc>`) && map.includes(`/events/ph/${makati.slug}</loc>`), 'the sitemap: ' + map.slice(0, 600))
expect((await read('/sitemap.xml')).includes('/sitemap-events.xml'), 'the sitemaps\' index lists the events\'')
step('without scripts: the park\'s Event and the sitemap; the home noindex')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup map e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
