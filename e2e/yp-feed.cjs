// 黄页 to the plaza's feed, the list's 咨询 and its map, in a real browser
// (docs/YELLOW_PAGES_DESIGN.md §22.8, the third batch's third part): one
// listed with 同时发到动态 is in the feed with its card; one listed without
// it is sent from 我的黄页, once. On a computer a category's list has the
// map beside it, each line's number its pin's; one who comes to you only an
// area; a pin tapped lights its line; 咨询 on a line opens the first
// message; 返回 over its page leads back to the list with its filter, and a
// recommendation made there shows on its line. A store sends its own entry to the feed from 市场营销 → 黄页 (its
// plaza post of the day); a new one ticked to go too waits for tomorrow.
// Posts are let out in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/yp-feed.cjs   (seed data, OTP_DEV_ECHO=true, GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')
const { backKept } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('yp-feed.cjs moves a store\'s day back: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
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
const digits7 = () => String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': `e2e-${Date.now()}-${Math.random()}` } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function customer(name, viewport) {
  const page = await open(viewport)
  await page.goto(BASE + '/account/login?next=/me')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  await api(page, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}` })
  return page
}

// ---- the platform: Makati's plaza open, the directory open in the Philippines ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const makati = (await api(admin, 'GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
// a new account's entries wait for the platform: let them out
async function letOut(code) {
  const r = await api(admin, 'GET', `/admin/community/yp?tab=review&q=${code}&country=&offset=0`)
  const w = r.entries.find(x => x.code === code)
  if (w?.case_id) await api(admin, 'POST', `/admin/community/cases/${w.case_id}/decide`, { decision: 'keep' })
}
// the plaza's feed in Makati: it settles on a city, or asks for one first
async function feedOf(page) {
  await page.goto(BASE + '/plaza')
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('plaza-city'))
  await page.click(`${tid('city')}[data-id="${makati.id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.click('[data-tab=new]')
}
async function list(page, entry) {
  const e = await api(page, 'POST', '/customer/yp', { kind: 'business', own: true, category: 'movers', phones: [`+63917${digits7()}`],
    hours: { mode: '24h' }, langs: ['zh'], notes_ok: true, not_same: true, ...entry })
  await letOut(e.code)
  return e
}

// a run before left its own on the same spots: out of the way
sql(`UPDATE yp_entries SET status = 'deleted' WHERE name ~ '^(林记搬家|赵师傅小货车|钱师傅上门搬运) [0-9]+$'`)

// ---- 同时发到动态: in the feed with its card ----
const lin = await customer('林老板')
const linName = `林记搬家 ${stamp}`
const sent = await list(lin, { name: linName, tagline: '两房一厅半天搬完', place_mode: 'shop', address: 'Jupiter St 12, Makati',
  at: [MAKATI.latitude + 0.004, MAKATI.longitude + 0.002], to_feed: true })
expect(sent.feed === 'in', `sent with it: ${JSON.stringify(sent)}`)
const wu = await customer('小吴')
await feedOf(wu)
const post = wu.locator(`${tid('plaza-card')}[data-id="${sent.post_id}"]`)
await post.waitFor()
expect((await post.innerText()).includes(linName), 'its card says its name')
await post.locator(`${tid('card-yp')}[data-code="${sent.code}"]`).waitFor()
await shot(wu, 'yp-feed-01-in-feed')
await post.click()
await wu.waitForURL(u => u.pathname === `/directory/${sent.code}`)
step('同时发到动态: the entry\'s post is in the feed as the entry\'s card, which opens its page')

// ---- later, from 我的黄页, once ----
const zhao = await customer('赵师傅')
const zhaoName = `赵师傅小货车 ${stamp}`
const later = await list(zhao, { name: zhaoName, tagline: '一吨小货车，跑大马尼拉', place_mode: 'shop', address: 'Mars St 3, Makati',
  at: [MAKATI.latitude - 0.003, MAKATI.longitude + 0.005] })
expect(!later.feed, 'not sent unless said')
await zhao.goto(BASE + '/me/directory')
const row = zhao.locator(`${tid('yp-mine-row')}[data-code="${later.code}"]`)
await row.locator(tid('yp-mine-feed')).click()
await row.locator(`${tid('yp-mine-fed')}[data-feed=in]`).waitFor()
expect(!(await row.locator(tid('yp-mine-feed')).count()), 'once')
await shot(zhao, 'yp-feed-02-mine-sent')
await feedOf(wu)
await wu.locator(`${tid('plaza-card')}[data-id="${later.post_id}"] ${tid('card-yp')}`).waitFor()
step('我的黄页: 发到动态 once, then 已发到动态; it is in the feed')

// ---- a computer: the list, its numbers on the map, a round for one who comes to you ----
const qian = await customer('钱师傅')
const visits = await list(qian, { name: `钱师傅上门搬运 ${stamp}`, place_mode: 'visit', visit_km: 10, at: [MAKATI.latitude + 0.01, MAKATI.longitude - 0.01] })
const pc = await customer('小孙', { width: 1440, height: 900 })
await pc.goto(BASE + `/directory/ph/${makati.slug}/movers`)
await pc.waitForSelector(tid('yp-list'))
const pin = `${tid('yp-map-pin')}[data-code="${sent.code}"]`
await pc.waitForSelector(pin)
await pc.waitForSelector(`${tid('yp-map-area')}[data-code="${visits.code}"]`)
expect(!(await pc.locator(`${tid('yp-map-pin')}[data-code="${visits.code}"]`).count()), 'one who comes to you is never a pin')
await pc.waitForSelector(tid('yp-map-area-note'))
const linRow = pc.locator(`${tid('yp-item')}[data-code="${sent.code}"]`)
const no = await linRow.locator(tid('yp-item-no')).innerText()
expect((await pc.locator(pin).textContent()).trim() === no.trim(), `its pin has its line's number ${no}`)
await pc.mouse.move(5, 5)
await pc.click(pin)
await pc.waitForSelector(`${tid('yp-item')}.lit[data-code="${sent.code}"]`)
await shot(pc, 'yp-feed-03-map-pc')
step('a computer: the map beside the list, each line\'s number on its pin, one who comes to you an area; a pin lights its line')

// ---- 咨询 on a line: the first message ----
await linRow.locator(tid('yp-item-ask')).click()
await pc.waitForURL(u => u.pathname === `/directory/${sent.code}`)
await pc.waitForSelector(tid('yp-chat-sheet'))
expect(!new URL(pc.url()).searchParams.has('ask'), 'the address is the entry\'s own again')
await shot(pc, 'yp-feed-04-ask')
// one's own line has no 咨询
await lin.goto(BASE + `/directory/ph/${makati.slug}/movers`)
await lin.waitForSelector(`${tid('yp-item')}[data-code="${sent.code}"]`)
expect(!(await lin.locator(`${tid('yp-item')}[data-code="${sent.code}"] ${tid('yp-item-ask')}`).count()), 'no 咨询 on one\'s own')
step('咨询 on a line opens its page with the first message; none on one\'s own')

// ---- 返回 on a computer (docs/POST_PAGE_DESIGN.md §10) ----
await pc.goto(BASE + `/directory/ph/${makati.slug}/movers`)
await linRow.waitFor()
await pc.click(tid('yp-f-zh'))
await pc.waitForSelector(`${tid('yp-f-zh')}[aria-pressed=true]`)
const zhOn = () => pc.locator(tid('yp-f-zh')).getAttribute('aria-pressed')
const entry = { card: linRow, link: linRow.locator(tid('yp-item-name')), over: 'yp-entry' }
expect((await linRow.innerText()).includes('👍 0'), `not recommended yet: ${await linRow.innerText()}`)
await backKept(pc, { ...entry, shot: () => shot(pc, 'yp-feed-05-pc-back'), do: async () => {
  await pc.click(tid('yp-recommend'))
  await pc.waitForSelector(`${tid('yp-recommend')}.on`)
} })
expect((await linRow.innerText()).includes('👍 1'), `recommended on its page, its line says so: ${await linRow.innerText()}`)
expect(await zhOn() === 'true', '会中文 is still on')
// another category of the group is the same list still, its filters on; and back
await pc.locator(`${tid('yp-siblings')} a:not([data-cat=movers])`).first().click()
await pc.waitForURL(u => !u.pathname.endsWith('/movers'))
await linRow.waitFor({ state: 'detached' })
expect(await zhOn() === 'true', '会中文 goes along to the next category')
await pc.goBack()
await linRow.waitFor()
expect(await zhOn() === 'true', 'and back')
await backKept(pc, { ...entry, home: '/directory' })
await pc.waitForSelector(tid('yp-directory'))
step('返回 over an entry on a computer leads back to the list with its filter, 👍 1 on its line; opened by a link, to the directory')

// ---- a store: its own entry to the feed, the store's plaza post of the day ----
const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
// today's plaza post left by a run before, or another script, moved to yesterday; its entries not sent yet
sql(`UPDATE posts SET plaza_day = plaza_day - 3 WHERE branch_id = ${bid} AND plaza IN ('in', 'held') AND plaza_day >= current_date - 2`)
sql(`UPDATE posts SET plaza = '' WHERE yp_id IN (SELECT id FROM yp_entries WHERE branch_id = ${bid})`)
for (const e of (await api(owner, 'GET', `/merchant/branches/${bid}/yp`)).entries) {
  if (!e.auto) await api(owner, 'DELETE', `/merchant/branches/${bid}/yp/${e.code}`)
}
sql(`UPDATE yp_entries SET created_at = created_at - interval '2 days' WHERE branch_id = ${bid} AND NOT auto`)
await owner.goto(BASE + '/merchant/yp')
await owner.waitForSelector(tid('store-yp-form'))
await owner.click(tid('store-yp-feed'))
await owner.waitForSelector(`${tid('store-yp-feed-row')}[data-feed=in], ${tid('store-yp-feed-row')}[data-feed=held]`)
expect(!(await owner.locator(tid('store-yp-feed')).count()), 'once')
await shot(owner, 'yp-feed-05-store-sent')
// a new one ticked to go too: today's is out, it waits
await owner.click(tid('store-yp-new'))
await owner.fill(tid('store-yp-f-name'), `马卡蒂小馆 宴会 ${stamp}`.slice(0, 40))
await owner.selectOption(tid('store-yp-f-category'), 'catering')
await owner.check(tid('store-yp-f-feed-on'))
await owner.click(tid('store-yp-save'))
await owner.waitForSelector(`${tid('store-yp-note')}:has-text("明天可以补发")`)
const extra = owner.locator(tid('store-yp-extra'), { hasText: `宴会 ${stamp}` })
await extra.locator(tid('store-yp-extra-feed')).waitFor()
await extra.locator(tid('store-yp-extra-feed')).click()
await owner.waitForSelector(`${tid('store-yp-note')}[data-bad]:has-text("明天再发")`)
await shot(owner, 'yp-feed-06-store-full')
step('a store: its own entry to the feed once; a new one ticked to go too waits for tomorrow')

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('yp-feed: all good')
})().catch(e => { console.error(e); process.exit(1) })
