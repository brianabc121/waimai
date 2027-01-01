// 房屋 第三批③ 产权核验 in a real browser (docs/HOMES_DESIGN.md §23.10, FY59):
// a lister puts a flat up in Makati and, from 我的房屋, sends its title to
// the platform: 产权证 and 房东证件, one photo at a time, with a note. The
// platform opens the photos from 社区 → 房屋 → 核验 (the files are sealed,
// each look is in the log) and sends it back with a reason; the lister reads
// why, takes a clearer photo and sends again; the platform lets it through.
// The home's page says 产权已核验 with what it means, and 已核验 in the
// channel's filters finds it. The papers never show on the page.
// (A store's 委托已核验 and 执照已核对 are in e2e/homes-store.cjs.)
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-check.cjs   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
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
// away from where the other scripts put their homes
const HERE = { latitude: 14.5489, longitude: 121.0461 }
async function open(viewport = { width: 390, height: 844 }, geolocation = HERE) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation, permissions: ['geolocation'] })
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
const word = `Bonifacio${stamp}`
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
// a picture drawn in the page, different every run and every n
async function picture(page, n, name = 'room.png', papers = false) {
  const b64 = await page.evaluate(([seed, k, papers]) => {
    const c = document.createElement('canvas'); c.width = 900; c.height = 640
    const g = c.getContext('2d'); g.fillStyle = `hsl(${(seed + k * 71) % 360} 28% 90%)`; g.fillRect(0, 0, 900, 640)
    for (let i = 0; i < 18; i++) { g.fillStyle = `hsl(${(seed * 13 + k * 41 + i * 59) % 360} 50% 46%)`; g.fillRect((seed * 9 + k * 37 + i * 71) % 800, (seed * 7 + k * 19 + i * 53) % 560, 80, 60) }
    if (papers) { g.fillStyle = '#222'; g.font = '40px sans-serif'; g.fillText(`TCT No. ${seed}-${k}`, 60, 80) }
    return c.toDataURL('image/png').split(',')[1]
  }, [stamp + 29, n, papers])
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
async function addPhotos(page, files) {
  const before = await page.locator(tid('hc-photo')).count()
  await page.setInputFiles(tid('hc-file'), files)
  await page.waitForFunction(n => document.querySelectorAll('[data-testid=hc-photo] img').length === n, before + files.length)
}

// ---- the platform: Makati's plaza open, homes open in the Philippines ----
const admin = await open({ width: 1440, height: 900 }, MAKATI)
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = (plazas.plazas ?? plazas).find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
const countries = await api(admin, 'GET', '/admin/community/homes-countries')
const ph = (countries.countries ?? countries).find(c => c.code === 'PH')
expect(ph, 'the Philippines has its row of homes')
if (ph.mode !== 'open') await api(admin, 'PUT', '/admin/community/homes-countries', { ...ph, mode: 'open' })

// ---- a lister puts a flat up, and the platform lets it out ----
const lin = await open()
await lin.goto(BASE + '/homes')
await toMakati(lin, makati.id)
await lin.click(tid('homes-new'))
await signIn(lin)
await lin.waitForURL(u => u.pathname === '/homes/new')
await gate(lin, `何房东${stamp}`)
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
await lin.fill(tid('home-f-building'), `Grand Hyatt ${word}`)
await lin.fill(tid('home-f-area'), 'Bel-Air')
await lin.fill(tid('home-f-beds'), '2')
await lin.fill(tid('home-f-baths'), '1')
await lin.fill(tid('home-f-size'), '58')
await lin.click(`${tid('home-f-furnish')}[data-furnish=full]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await lin.fill(tid('home-f-price'), '42000')
await lin.selectOption(tid('home-f-advance'), '1')
await lin.selectOption(tid('home-f-deposit'), '2')
await lin.selectOption(tid('home-f-fee-assoc'), 'in')
await lin.fill(tid('home-f-title'), `${word} 两房 房东自己的房子`)
await lin.fill(tid('home-f-intro'), '我自己的房子，产权证在我名下，可以给你看。')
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
await lin.waitForSelector(`${tid('home-page')}[data-phase=open]`)
expect(await lin.locator(`${tid('home-marks')} [data-mark=none]`).count() === 1, 'no mark yet: 未核验')
expect(await lin.locator(tid('home-check-link')).count() === 1, 'the lister is asked to get it verified')
step(`a lister puts ${code} up (₱42,000, two bedrooms) and the platform lets it out; its page says 未核验 and asks the lister for the papers`)

// ---- from 我的房屋: the title and the owner's ID, one photo at a time ----
await lin.goto(BASE + '/me/homes')
const mine = lin.locator(`${tid('homes-mine-row')}[data-code="${code}"] ${tid('homes-mine-check')}`)
await mine.waitFor()
expect(await mine.getAttribute('data-check') === 'none', 'nothing sent yet')
await mine.click()
await lin.waitForURL(u => u.pathname === `/me/homes/${code}/check`)
await lin.waitForSelector(tid('hc-form'))
const kinds = await lin.locator(`${tid('hc-form')} .hk-kind`).evaluateAll(es => es.map(e => e.getAttribute('data-kind')))
expect(kinds.join() === 'title,lease', 'a person sends a title or a lease: ' + kinds)
expect(await lin.isChecked(`${tid('hc-form')} .hk-kind[data-kind=title] input`), 'the title is the first')
expect(await lin.locator(`${tid('hc-send')}[disabled]`).count() === 1, 'nothing to send without a photo')
await addPhotos(lin, [await picture(lin, 11, 'tct.png', true)])
await addPhotos(lin, [await picture(lin, 12, 'id.png', true)])
expect(await lin.locator(`${tid('hc-state')}[data-status=draft]`).count() === 1, 'a draft till it is sent')
await lin.fill(tid('hc-note'), `产权证第一页和我的护照 ${stamp}`)
await shot(lin, 'hcheck-01-form')
await lin.click(tid('hc-send'))
await lin.waitForSelector(`${tid('hc-state')}[data-status=pending]`)
expect(!(await lin.locator(tid('hc-form')).count()), 'nothing to change while it waits')
expect(await lin.locator(tid('hc-back')).count() === 1, 'it can be taken back while it waits')
await shot(lin, 'hcheck-02-waiting')
await lin.goto(BASE + '/me/homes')
await lin.locator(`${tid('homes-mine-row')}[data-code="${code}"] ${tid('homes-mine-check')}[data-check=pending]`).waitFor()
step('from 我的房屋 the lister sends 产权证 and the ID, one photo at a time, with a note; it waits, and could be taken back')

// ---- the platform looks and sends it back with a reason ----
await admin.goto(BASE + '/admin/community/homes?tab=checks')
await admin.waitForSelector(tid('cyh-checks'))
await admin.locator(tid('cyh-checks-n')).waitFor()
const n = Number((await admin.locator(tid('cyh-checks-n')).textContent()) || 0)
expect(n >= 1, 'the tab says how many wait: ' + n)
const row = admin.locator(`${tid('cyk-row')}[data-code="${code}"]`)
await row.waitFor()
const rowText = await row.innerText()
expect(rowText.includes('产权证') && rowText.includes(`产权证第一页和我的护照 ${stamp}`) && rowText.includes('Bel-Air'), 'what was sent, its note and where: ' + rowText)
await row.locator(tid('cyk-look')).click()
await row.locator(tid('cyk-photos')).waitFor()
await admin.waitForFunction(c => {
  const imgs = [...document.querySelectorAll(`[data-testid=cyk-row][data-code="${c}"] [data-testid=cyk-photo]`)]
  return imgs.length === 2 && imgs.every(i => i.complete && i.naturalWidth > 0)
}, code)
await shot(admin, 'hcheck-03-admin-look')
await row.locator(tid('cyk-no')).click()
await row.locator(tid('cyk-reason')).fill('产权证上的名字看不清楚，请拍清楚有名字的那一页')
await row.locator(tid('cyk-no-go')).click()
await admin.waitForSelector(`${tid('cyk-row')}[data-code="${code}"]`, { state: 'detached' })
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-checks?status=refused')), admin.click(tid('cyk-t-refused'))])
await admin.locator(`${tid('cyk-row')}[data-code="${code}"]`).waitFor()
step('the platform opens both photos from 社区 → 房屋 → 核验 and sends it back: the name cannot be read')

// ---- the lister reads why, sends a clearer photo ----
await lin.goto(BASE + `/me/homes/${code}/check`)
await lin.waitForSelector(`${tid('hc-state')}[data-status=refused]`)
expect((await lin.innerText(tid('hc-reason'))).includes('名字看不清楚'), 'the reason is there')
await shot(lin, 'hcheck-04-refused')
await lin.click(tid('hc-again'))
await lin.waitForSelector(tid('hc-form'))
await addPhotos(lin, [await picture(lin, 21, 'tct-clear.png', true)])
await addPhotos(lin, [await picture(lin, 22, 'id.png', true)])
await lin.fill(tid('hc-note'), '重新拍了产权证有名字的那页')
await lin.click(tid('hc-send'))
await lin.waitForSelector(`${tid('hc-state')}[data-status=pending]`)
step('the lister reads why, takes a clearer photo and sends again')

// ---- the platform lets it through ----
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-checks?status=pending')), admin.click(tid('cyk-t-pending'))])
const again = admin.locator(`${tid('cyk-row')}[data-code="${code}"]`)
await again.waitFor()
expect((await again.innerText()).includes('之前没通过 1 次'), 'it says it was refused once before')
await again.locator(tid('cyk-look')).click()
await again.locator(tid('cyk-photos')).waitFor()
await again.locator(tid('cyk-ok')).click()
await admin.waitForSelector(`${tid('cyk-row')}[data-code="${code}"]`, { state: 'detached' })
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-checks?status=ok')), admin.click(tid('cyk-t-ok'))])
await admin.locator(`${tid('cyk-row')}[data-code="${code}"]`).waitFor()
await shot(admin, 'hcheck-05-admin-ok')
step('the platform lets it through; it is under 已通过')

// ---- the home says 产权已核验, never the papers ----
await lin.goto(BASE + `/me/homes/${code}/check`)
await lin.waitForSelector(`${tid('hc-state')}[data-status=ok]`)
expect((await lin.innerText(tid('hc-mark'))).includes('产权已核验'), 'the mark and till when')
await shot(lin, 'hcheck-06-ok')
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + `/homes/${code}`)
await pc.waitForSelector(`${tid('home-page')}[data-phase=open]`)
const mark = pc.locator(`${tid('home-marks')} [data-mark=papers]`)
await mark.waitFor()
const markText = await mark.innerText()
expect(markText.includes('产权已核验') && markText.includes('产权证'), 'the mark says what was checked: ' + markText)
expect((await pc.innerText(tid('home-marks'))).includes('不代表平台担保'), 'and what it is not')
expect(!(await pc.locator(tid('home-check-link')).count()), 'a reader is not asked for papers')
const html = await pc.content()
expect(!html.includes(`TCT No. ${stamp + 29}`) && !/house_doc|check\/files/.test(html), 'the papers are nowhere on the page')
await shot(pc, 'hcheck-07-page')
step('its page says 产权已核验 with what was checked and what it is not; the papers are nowhere on it')

// ---- 已核验 in the filters finds it ----
await pc.goto(BASE + '/homes')
await toMakati(pc, makati.id)
const box = pc.locator(`${tid('homes-search')}:visible`)
await box.fill(word)
await Promise.all([pc.waitForResponse(r => /\/api\/v1\/homes\/list\?/.test(r.url()) && r.url().includes(word)), box.press('Enter')])
await pc.locator(`${tid('homes-list')} ${tid('home-card')}[data-code="${code}"]`).waitFor()
await pc.locator(`${tid('homes-filter')}:visible`).first().click()
await pc.waitForSelector(tid('homes-filter-sheet'))
const checked = pc.waitForResponse(r => /\/api\/v1\/homes\/list\?/.test(r.url()) && r.url().includes('checked=1'))
await pc.check(tid('homes-sf-checked'))
await pc.click(tid('homes-sf-done'))
await checked
const card = pc.locator(`${tid('homes-list')} ${tid('home-card')}[data-code="${code}"]`)
await card.waitFor()
expect((await card.innerText()).includes('产权已核验'), 'its card carries the mark')
await shot(pc, 'hcheck-08-filter')
step('已核验 in the filters finds it, its card carrying the mark')

// ---- its bedrooms put right keep the mark; another floor does not (FY59) ----
async function change(what) {
  await lin.goto(BASE + `/homes/${code}/edit`)
  for (const n of [1, 2]) { await lin.waitForSelector(`${tid('home-form')}[data-step="${n}"]`); await lin.click(`${tid('home-f-next')}:not([disabled])`) }
  await lin.waitForSelector(`${tid('home-form')}[data-step="3"]`)
  await what()
  await lin.click(tid('home-f-next'))
  await lin.waitForSelector(`${tid('home-form')}[data-step="4"]`)
  await lin.click(tid('home-f-publish'))
  await lin.waitForURL(u => u.pathname === `/homes/${code}`)
  await lin.waitForSelector(tid('home-page'))
}
await change(() => lin.fill(tid('home-f-beds'), '3'))
expect(await lin.locator(`${tid('home-marks')} [data-mark=papers]`).count() === 1 && !(await lin.locator(tid('home-papers-gone')).count()), 'the mark stays with a bedroom more')
await change(() => lin.selectOption(tid('home-f-band'), 'high'))
expect((await lin.innerText(tid('home-papers-gone'))).includes('要重新交'), 'moved: the lister is told to send them again')
expect(await lin.locator(`${tid('home-marks')} [data-mark=papers]`).count() === 0, 'and the mark is gone')
await shot(lin, 'hcheck-09-moved')
step('a bedroom more keeps the mark; moved to another floor the mark goes, and the lister is told to send the papers again')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('homes-check: all good')
})().catch(e => { console.error(e); process.exit(1) })
