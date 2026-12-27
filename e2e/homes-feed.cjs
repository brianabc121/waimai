// 房屋 第二批③ in a real browser (docs/HOMES_DESIGN.md §23.7): a lister
// puts a flat up in Makati with 同时发到动态 ticked, and the platform lets it
// out; its post is in Makati's feed with the home's card. A reader finds it
// there, comments on the post, opens the home from the card, shares it (its
// link and QR, a poster saved, its card copied for a chat). The lister marks
// it rented: the post leaves the feed and the card says so. A home to rent
// written in the directory (黄页) is sent to 房屋 (HY50).
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-feed.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { patientReads } = require('./lib.cjs')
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
// 同时发到动态 (FY29): left off unless ticked
expect(!(await lin.isChecked(tid('home-f-feed-on'))), 'the feed is not ticked by itself')
await lin.check(tid('home-f-feed-on'))
await shot(lin, 'homes-feed-01-tick')
await lin.click(tid('home-f-publish'))
await lin.waitForURL(u => /^\/homes\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(lin.url()).pathname.split('/')[2]
const pending = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${code}`)).homes.find(h => h.code === code)
expect(pending && pending.case_id, `${code} waits with a case`)
await api(admin, 'POST', `/admin/community/cases/${pending.case_id}/decide`, { decision: 'keep' })
await lin.reload()
await lin.waitForSelector(`${tid('home-mine')}[data-status=published]`)
const fed = await lin.locator(tid('home-fed')).getAttribute('href')
expect(/^\/p\/\d+$/.test(fed ?? ''), `its post in the feed: ${fed}`)
const postId = Number(fed.split('/')[2])
expect(await lin.locator(tid('home-feed')).count() === 0, 'once a home: no second 发到动态')
step(`a lister puts ${code} up in Legazpi Village (₱28,000, one bedroom) with 同时发到动态 ticked; the platform lets it out, its post ${postId} goes with it`)


// ---- a reader finds it in the plaza's feed, with the home's card ----
async function customer(next, nickname) {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next.split('?')[0])
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}
async function plazaNew(p) {
  await p.goto(BASE + '/plaza')
  await p.waitForSelector(tid('plaza'))
  await p.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
  if (await p.locator(`${tid('plaza')}[data-city="${makati.id}"]`).count() === 0) {
    if (!(await p.locator(tid('plaza-cities')).count())) await p.click(tid('plaza-city'))
    await p.click(`${tid('city')}[data-id="${makati.id}"]`)
    await p.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
  }
  const feed = p.waitForResponse(r => r.url().includes('/feed?') && r.url().includes('tab=new'))
  await p.click('[data-tab=new]')
  await feed
  await p.waitForTimeout(200)
}
const ann = await customer('/plaza', `阿安${stamp}`)
await plazaNew(ann)
const card = ann.locator(`${tid('plaza-card')}[data-id="${postId}"]`)
await card.waitFor()
const tile = card.locator(`${tid('card-house')}[data-code="${code}"]`)
expect(await tile.getAttribute('data-state') === 'ok', 'the card is the home\'s, open')
const tileText = await tile.innerText()
expect(tileText.includes('₱28,000') && tileText.includes(title) && tileText.includes('45㎡'), `the card says the price, title and rooms: ${tileText}`)
await tile.evaluate(e => e.scrollIntoView({ block: 'center' }))
await shot(ann, 'homes-feed-02-plaza')
await card.click()
await ann.waitForURL(u => u.pathname === `/p/${postId}`)
const pc = ann.locator(`${tid('card-house')}[data-code="${code}"]`)
await pc.waitFor()
expect((await pc.innerText()).includes('₱28,000/月'), 'the post\'s card: a month\'s rent')
await ann.click(tid('post-comment'))
await ann.fill(tid('comment-box'), `周末能看房吗 ${stamp}`)
await ann.click(tid('comment-send'))
await ann.locator(tid('post-cm'), { hasText: `周末能看房吗 ${stamp}` }).waitFor()
await shot(ann, 'homes-feed-03-post')
await pc.click()
await ann.waitForURL(u => u.pathname === `/homes/${code}`)
await ann.waitForSelector(tid('home-page'))
step('a reader finds it in Makati\'s feed with the home\'s card (₱28,000, 1 房 · 45㎡), comments on the post, and its card opens the home')

// ---- 分享: link, QR, poster, its card ----
await ann.click(tid('home-menu'))
await ann.click(tid('home-share'))
await ann.waitForSelector(tid('home-share-sheet'))
expect((await ann.inputValue(tid('home-share-link'))).endsWith(`/homes/${code}`), 'its link')
await ann.waitForSelector(tid('home-share-qr'))
await shot(ann, 'homes-feed-04-share')
const dl = ann.waitForEvent('download')
await ann.click(tid('home-share-poster'))
const poster = await dl
expect(poster.suggestedFilename() === `home-${code}.png`, `the poster: ${poster.suggestedFilename()}`)
await poster.saveAs(`${SHOTS}/homes-feed-05-poster.png`)
await ann.click(tid('home-share-card'))
await ann.waitForSelector(tid('home-share-note'))
const clip = await ann.evaluate(() => JSON.parse(localStorage.getItem('card-clip') || 'null'))
expect(clip && clip.card.k === 'house' && clip.card.n === code && clip.name === title, `the card copied: ${JSON.stringify(clip)}`)
// pasted to the platform's support, the card goes as a home's
const cid = clip.card.id
const targets = await api(ann, 'POST', '/customer/chat-paste-targets', { k: 'house', id: cid })
expect(targets.targets.some(x => x.kind === 'support'), 'a home\'s card goes to support')
const looked = await api(ann, 'POST', '/customer/chat-cards', { cards: [{ k: 'house', id: cid }], msgs: [] })
expect(looked.cards[0].k === 'house' && looked.cards[0].state === 'ok' && looked.cards[0].unit === 'month', 'its card as the server reads it')
await ann.mouse.click(5, 5)
step('分享: its link and QR, a poster saved, its card copied for a chat (support takes it)')

// ---- rented: out of the feed ----
await lin.click(tid('home-done'))
await lin.waitForSelector(`${tid('home-page')}[data-phase=done]`)
await plazaNew(ann)
expect(await ann.locator(`${tid('plaza-card')}[data-id="${postId}"]`).count() === 0, 'a rented home\'s post leaves the feed')
const after = await api(ann, 'POST', '/customer/chat-cards', { cards: [{ k: 'house', id: cid }], msgs: [] })
expect(after.cards[0].state === 'ended', `its card says rented: ${after.cards[0].state}`)
step('rented: its post leaves the feed, its card says 已租出或卖出')

// ---- the directory sends a home to rent to 房屋 (HY50) ----
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
await ann.goto(BASE + '/directory/new')
await ann.waitForSelector(tid('yp-form'))
await ann.selectOption(tid('yp-f-top'), 'food')
await ann.selectOption(tid('yp-f-cat'), 'chinese-restaurant')
await ann.fill(tid('yp-f-name'), `Salcedo 房屋出租 一房一厅 ${stamp}`)
await ann.fill(tid('yp-f-phone'), `02 8${String(Math.floor(Math.random() * 1e7)).padStart(7, '0')}`)
await ann.waitForTimeout(900)
await ann.click(tid('yp-f-next'))
await ann.click('[data-pm=shop]')
await ann.click(tid('yp-f-map'))
await ann.click(tid('pin-confirm') + ':not([disabled])')
await ann.fill(tid('yp-f-address'), 'Jupiter St, Makati')
await ann.click(tid('yp-f-next'))
if (await ann.locator(tid('yp-notes')).count()) await ann.check(tid('yp-notes-ok'))
await ann.click(tid('yp-f-publish'))
await ann.waitForSelector(tid('yp-go-homes'))
expect((await ann.innerText(tid('yp-form-error'))).includes('房屋出租'), 'it says which words')
await shot(ann, 'homes-feed-06-yp')
await ann.click(tid('yp-go-homes'))
await ann.waitForURL(u => u.pathname === '/homes/new')
step('the directory sends “房屋出租” to 房屋 with a link to list it there')

// ---- a computer: the plaza's two columns with the home's card ----
const pc2 = await open({ width: 1440, height: 900 })
await pc2.goto(`${BASE}/p/${postId}`)
await pc2.waitForSelector(tid('card-msg'))
await shot(pc2, 'homes-feed-07-pc-post')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('homes-feed: all good')
})().catch(e => { console.error(e); process.exit(1) })
