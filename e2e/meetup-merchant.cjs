// 活动召集 第三批 in a real browser (docs/MEETUP_DESIGN.md §9): the owner of
// the Makati store opens 市场营销 → 活动召集 and starts a tasting at the
// store, with a coupon given at check-in and two goods shown; a title that
// reads as an offer is asked about first. A customer finds it on the store
// page's 动态 under 近期活动, opens it (商家, 本店推荐, 签到送券) and signs up.
// On the day the owner's page lists her, takes her four digits at the door,
// she has the coupon, and 活动数据 counts one checked in. Another customer
// holds a dinner at the store: the menu's dot and 在本店办的 show it, and the
// store comments under it in its own name.
// Times are moved in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-merchant.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('meetup-merchant.cjs moves the meetup\'s times: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
// run again on the same database: the event posts of an earlier run count
// against a brand's 2 a day in the feed, so they move to an earlier day
sql(`UPDATE posts SET plaza_day = plaza_day - 7 WHERE meetup_id IS NOT NULL AND plaza_day > current_date - 7`)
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
// a local time for a datetime-local field, on Manila's clock
const manila = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 16)

// ---- the platform: Makati's plaza open to customers, the model review off ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false })

// ---- the owner starts a tasting at the store ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
const couponName = `签到礼 ${letters}`
await api(owner, 'POST', `/merchant/branches/${bid}/coupons/batches`, { name: couponName, kind: 'store_threshold', value: 5000, threshold: 30000, valid_days: 7 })
await owner.goto(BASE + '/merchant/meetups')
await owner.waitForSelector(tid('store-meetups-page'))
await owner.waitForSelector(tid('nav-meetups'))
await owner.click(tid('store-meetup-new'))
await owner.waitForSelector(tid('store-meetup-form'))
const title = `新品试吃会 冬季川味 ${letters}`
await owner.fill(tid('smf-title'), `周末全场满300减50 ${letters}`)
await owner.fill(tid('smf-starts'), manila(Date.now() + 30 * 3600e3))
await owner.check(tid('smf-coupon-on'))
await owner.waitForSelector(`${tid('smf-coupon')} option:has-text("${couponName}")`, { state: 'attached' })
await owner.selectOption(tid('smf-coupon'), { label: (await owner.locator(`${tid('smf-coupon')} option:has-text("${couponName}")`).textContent()).trim() })
await owner.click(tid('smf-items-add'))
await owner.waitForSelector(tid('card-picker'))
const picks = owner.locator(`${tid('card-pick')}[data-kind=item]:not(.dis)`)
await picks.first().waitFor()
await picks.nth(0).click()
await picks.nth(1).click()
await owner.click(tid('card-send'))
await owner.waitForSelector(tid('card-picker'), { state: 'detached' })
expect(await owner.locator(tid('smf-item')).count() === 2, 'two goods shown')
await owner.fill(tid('smf-intro'), '主厨做了 6 款冬季新品，来尝尝给意见！免费，签到送券。')
await owner.fill(tid('smf-words'), '周末来店里试吃')
// the whole form in one shot: a tall window rather than fullPage, so the side menu runs all the way down
const vp = owner.viewportSize()
await owner.setViewportSize({ width: vp.width, height: 1360 })
await owner.evaluate(() => window.scrollTo(0, 0))
await owner.screenshot({ path: `${SHOTS}/hz-40-merchant-form.png` })
await owner.setViewportSize(vp)
await owner.click(tid('smf-publish'))
await owner.waitForSelector(tid('smf-anyway'))
step('a title that reads as an offer is asked about first')
await owner.fill(tid('smf-title'), title)
await owner.click(tid('smf-publish'))
await owner.waitForURL(u => /^\/merchant\/meetups\/\d+$/.test(u.pathname))
const mid = Number(new URL(owner.url()).pathname.split('/').pop())
await owner.waitForSelector(tid('sm-summary'))
await owner.waitForSelector(tid('sm-in-feed'))
step('the owner starts a tasting at the store, a coupon at check-in and two goods shown, in the feed too')
const m = await api(owner, 'GET', `/merchant/branches/${bid}/meetups/${mid}`)
expect(m.host_kind === 'brand' && m.place_kind === 'store' && m.coupon_batch && m.item_ids.length === 2, 'the meetup as set')
await owner.goto(BASE + '/merchant/meetups')
await owner.waitForSelector(`${tid('store-meetup')}[data-id="${mid}"]`)
await shot(owner, 'hz-41-merchant-list')

// ---- a customer finds it on the store page ----
const ann = await open()
await ann.goto(BASE + '/mall/s/makati')
await ann.click(tid('tab-feed'))
await ann.waitForSelector(tid('store-feed-meetups'))
const card = ann.locator(`${tid('store-feed-meetups')} ${tid('meetup-item')}[data-code="${m.code}"]`)
await card.waitFor()
await shot(ann, 'hz-42-store-feed')
await card.click()
await ann.waitForURL(u => u.pathname === `/events/${m.code}`)
await ann.waitForSelector(tid('meetup-items'))
expect(await ann.locator(`${tid('meetup-items')} .good`).count() === 2, 'its page shows the two goods')
expect((await ann.textContent(tid('meetup-coupon'))).includes('满'), 'its page says the coupon of checking in')
step('a customer finds it under 近期活动 on the store page: 本店推荐 and 签到送券 on its page')
await ann.click(tid('meetup-join'))
await signIn(ann)
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true })
await ann.goto(BASE + `/events/${m.code}`)
await ann.click(tid('meetup-join'))
await ann.check(tid('meetup-promise'))
await ann.click(tid('meetup-join-go'))
await ann.waitForSelector(`${tid('meetup-page')}[data-mine=going]`)
await shot(ann, 'hz-43-customer-page')
step('she signs up')

// ---- on the day: the owner takes her four digits; she has the coupon ----
sql(`UPDATE meetups SET starts_at = now() + interval '30 minutes', ends_at = now() + interval '150 minutes',
  closes_at = now() - interval '30 minutes', told = array_append(told, 'closed'),
  status = CASE WHEN status = 'open' THEN 'on' ELSE status END WHERE id=${mid}`)
const mine = await api(ann, 'GET', `/meetups/${m.code}`)
expect(/^\d{4}$/.test(mine.pass ?? ''), 'she has her four digits')
await owner.goto(BASE + `/merchant/meetups/${mid}`)
await owner.waitForSelector(`${tid('sm-people')} [data-status=going]`)
await owner.click(tid('sm-checkin'))
await owner.fill(tid('meetup-pass-input'), mine.pass)
await owner.click(tid('meetup-pass-go'))
await owner.waitForSelector(tid('meetup-ci-note'))
await shot(owner, 'hz-44-merchant-checkin')
await owner.keyboard.press('Escape')
await owner.goto(BASE + `/merchant/meetups/${mid}`)
await owner.waitForSelector(`${tid('sm-stats')}[data-arrived="1"]`)
await shot(owner, 'hz-45-merchant-manage')
await ann.reload()
await ann.waitForSelector(`${tid('meetup-coupon')}[data-given=true]`)
const got = Number(sql(`SELECT count(*) FROM customer_coupons c JOIN coupon_batches b ON b.id = c.batch_id WHERE b.name = '${couponName}'`))
expect(got === 1, `one coupon given at check-in (${got})`)
step('on the day the owner takes her four digits at the door, she has the coupon, 活动数据 counts her')

// ---- another customer holds a dinner at the store ----
const bea = await open()
await bea.goto(BASE + '/account/login')
await bea.fill(tid('login-phone'), phone())
await bea.check(tid('login-agree'))
await bea.click(tid('login-send'))
await bea.waitForURL(u => u.pathname !== '/account/login')
await api(bea, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true })
const dinner = await api(bea, 'POST', '/customer/meetups', {
  title: `川菜局 八人桌 ${letters}`, intro: '一起吃顿川菜', category: 'food', photos: [], starts_at: new Date(Date.now() + 50 * 3600e3).toISOString(), minutes: 120,
  place_kind: 'store', place_name: '', place_line: '', at: null, store_brand: 0, store_slug: 'makati', min_people: null, max_people: 8, plus_max: 0,
  close_minutes: 120, approve: false, questions: [], fee_kind: 'aa', fee_text: '约 ₱400', audience: 'public', groups: [], list_shown: true,
  to_feed: false, words: '', lang: 'zh', notes_ok: true, anyway: false, checkin: true,
})
// a new account's first ones wait for the platform: let it out
sql(`UPDATE posts SET status = 'published', held = false WHERE meetup_id = ${dinner.id}`)
// the menu's first numbers come late, read before the store looked: they do not bring the dot back
let free, read
const held = new Promise(r => { free = r }), counted = new Promise(r => { read = r })
await owner.route(/\/badges\?parts=.*meetups/, async r => {
  const res = await r.fetch()
  read((await res.json()).meetups)
  await held
  await r.fulfill({ response: res })
}, { times: 1 })
await owner.goto(BASE + '/merchant/meetups')
await owner.waitForSelector(tid('nav-meetups-new'))
expect(await counted === 1, 'the menu counted it before the store looked')
const seen = owner.waitForResponse(r => r.url().endsWith('/meetup-seen'))
await owner.click('[data-tab=here]')
await seen
const late = owner.waitForResponse(r => /\/badges\?parts=.*meetups/.test(r.url()))
free()
await (await late).finished()
await owner.waitForSelector(`${tid('store-meetup')}[data-id="${dinner.id}"]`)
await owner.click(`${tid('store-meetup')}[data-id="${dinner.id}"] ${tid('store-meetup-comment')}`)
await owner.fill(tid('store-meetup-comment-text'), '已为大家留好 8 人桌')
await owner.click(tid('store-meetup-comment-send'))
await owner.waitForSelector(tid('store-meetups-note'))
await shot(owner, 'hz-46-merchant-here')
await owner.waitForSelector(tid('nav-meetups-new'), { state: 'detached' })
const talk = await api(bea, 'GET', `/meetups/${dinner.code}`)
expect((talk.post?.comments ?? []).some(c => c.author.kind === 'brand' && c.body.includes('8 人桌')), 'the store\'s comment is under it')
step('a customer\'s dinner at the store: the dot, 在本店办的, the store comments in its own name')

if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('meetup-merchant ok')
})().catch(e => { console.error(e); process.exit(1) })
