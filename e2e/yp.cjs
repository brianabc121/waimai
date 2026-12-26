// 黄页 in a real browser (docs/YELLOW_PAGES_DESIGN.md, the first batch): a new
// customer opens the plaza's sixth channel 黄页 in Makati and lists their own
// aircon cleaning from its corner (the community's first words once; three
// steps: a personal service, its number checked with a code, comes to you
// within 10 km, 登记须知 once); a new account's listing waits for the
// platform, whose 黄页 tab lists it and sends it to its post's case, which
// lets it out. A neighbour finds it under 生活服务, signs in to see its number
// right in the list, recommends it and writes a comment (the community's
// first words on the way), reports it as false; the lister folds the comment
// and pauses it from 我的黄页 and back. The neighbour recommends a restaurant
// (推荐一家): it says 网友登记 · 未认领 and its number finds it. On a computer the twelve
// blocks count it and the big search finds it; the platform makes the
// directory read-only in the Philippines and the channel says so.
// Usage: BASE_URL=http://localhost:8080 node e2e/yp.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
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
const digits7 = () => String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
// in the middle of the screen, clear of the corner's button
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
// the channel settles on a city, or asks for one first
async function toMakati(page, id) {
  await page.waitForSelector(tid('yp-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=yp-directory]'))
  // the directory may be there before the list of cities, and a tap then
  // opens the choice of a place instead
  await page.waitForFunction(() => performance.getEntriesByType('resource').some(r => r.name.includes('/plaza/cities?') && r.responseEnd > 0))
  await page.evaluate(() => new Promise(r => setTimeout(r, 50)))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('yp-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.waitForSelector(tid('yp-directory'))
}
// the case of a listing's post, from the platform's 黄页 tab
async function letOut(code) {
  const r = await api(admin, 'GET', `/admin/community/yp?tab=review&q=${code}&country=&offset=0`)
  const e = r.entries.find(x => x.code === code)
  expect(e && e.case_id, `${code} waits with a case`)
  await api(admin, 'POST', `/admin/community/cases/${e.case_id}/decide`, { decision: 'keep' })
}

// ---- the platform: Makati's plaza open, the directory open in the Philippines ----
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
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })

// ---- a new customer lists their own aircon cleaning ----
const chen = await open()
await chen.goto(BASE + '/directory')
await toMakati(chen, makati.id)
await chen.waitForSelector(`${tid('plaza-ch-yp')}.router-link-active, ${tid('plaza-ch-yp')}[aria-current]`)
expect(await chen.locator(tid('yp-top')).count() === 12, 'twelve tiles')
await shot(chen, 'yp-01-home')
await chen.click(tid('yp-new'))
await signIn(chen)
await chen.waitForURL(u => u.pathname === '/directory/new')
await gate(chen, `陈师傅${stamp}`)
await chen.waitForSelector(tid('yp-form'))
step('a new customer opens 黄页 in Makati (twelve tiles); 登记一条 signs them in and asks for the community\'s first words')

const name = `陈师傅 · 空调清洗 ${stamp}`
const mobile = `0917 ${digits7()}`
await chen.click('[data-kind=person]')
await chen.selectOption(tid('yp-f-top'), 'services')
await chen.selectOption(tid('yp-f-cat'), 'aircon')
await chen.fill(tid('yp-f-name'), name)
await chen.fill(tid('yp-f-phone'), mobile)
await chen.waitForTimeout(900) // the same shop listed before? (none)
expect(!(await chen.locator(tid('yp-same')).count()), 'nothing like it yet')
await shot(chen, 'yp-02-form-1')
await chen.click(tid('yp-f-next'))
await chen.fill(tid('yp-f-tagline'), '挂机柜机清洗加氟，当天上门')
expect(await chen.isDisabled(tid('yp-f-next')), 'a personal service checks its number first')
await chen.click(tid('yp-f-verify'))
await chen.waitForFunction(() => document.querySelector('[data-testid=yp-f-code]')?.value?.length === 6) // OTP_DEV_ECHO
await chen.click(tid('yp-f-code-go'))
await chen.waitForSelector(tid('yp-f-checked'))
await chen.click('[data-pm=visit]')
await chen.click('[data-km="10"]')
await chen.click(tid('yp-f-map'))
await chen.click(tid('pin-confirm') + ':not([disabled])')
await chen.fill(tid('yp-f-price'), '挂机清洗 ₱800 起')
await chen.fill(tid('yp-f-intro'), '做空调十年，Makati、BGC 都去。')
await shot(chen, 'yp-02-form-2')
await chen.click(tid('yp-f-next'))
await chen.waitForSelector(tid('yp-notes'))
await chen.waitForSelector(tid('yp-held'))
expect((await chen.innerText(tid('yp-item-name'))).includes(name), 'the preview')
await chen.check(tid('yp-notes-ok'))
await shot(chen, 'yp-02-form-3')
await chen.click(tid('yp-f-publish'))
await chen.waitForURL(u => /^\/directory\/[A-Za-z0-9]{8}$/.test(u.pathname))
const code = new URL(chen.url()).pathname.split('/')[2]
await chen.waitForSelector(`${tid('yp-entry')}[data-state=review]`)
await chen.waitForSelector(tid('yp-mine-bar'))
await shot(chen, 'yp-03-entry-review')
step(`three steps (a personal service, its number checked with a code, comes to you within 10 km), 登记须知 once; ${code} waits for the platform`)

// ---- the platform's 黄页 tab sends it to its post's case ----
await admin.goto(BASE + '/admin/community/yp')
const row = admin.locator(`${tid('cyy-row')}[data-code="${code}"]`)
await row.waitFor()
await row.click()
await admin.waitForSelector(tid('cyy-detail'))
expect((await admin.innerText(tid('cyy-who'))).includes(`陈师傅${stamp}`), 'its lister on the tab')
expect((await admin.innerText(tid('cyy-detail'))).includes('已验证'), 'its number checked')
await shot(admin, 'yp-04-admin-tab')
const caseHref = await admin.getAttribute(tid('cyy-case'), 'href')
const caseID = Number(new URL(BASE + caseHref).searchParams.get('case'))
expect(caseID > 0, `its post's case: ${caseHref}`)
await api(admin, 'POST', `/admin/community/cases/${caseID}/decide`, { decision: 'keep' })
await chen.reload()
await chen.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
step('the platform\'s 黄页 tab lists it with its lister and its checked number; its post\'s case lets it out')

// ---- a neighbour finds it, sees its number, recommends it, comments, reports ----
const ann = await open()
await ann.goto(BASE + '/directory')
await toMakati(ann, makati.id)
await ann.click(`${tid('yp-top')}[data-top=services]`)
await ann.waitForSelector(tid('yp-list-page'))
const item = ann.locator(`${tid('yp-item')}[data-code="${code}"]`)
await item.waitFor()
expect((await item.innerText()).includes('电话已验证'), 'its mark')
await shot(ann, 'yp-05-list')
await tap(item.locator(tid('yp-reveal')))
await signIn(ann)
await ann.waitForSelector(tid('yp-list-page'))
await tap(ann.locator(`${tid('yp-item')}[data-code="${code}"] ${tid('yp-reveal')}`))
const nums = ann.locator(`${tid('yp-item')}[data-code="${code}"] ${tid('yp-item-numbers')}`)
await nums.waitFor()
expect((await nums.innerText()).replace(/\D/g, '').includes(mobile.replace(/\D/g, '').slice(-7)), 'its number, right in the list')
await shot(ann, 'yp-06-number')
step('a neighbour finds it under 生活服务 and, signed in on the way, sees its number right in the list')

await tap(ann.locator(`${tid('yp-item')}[data-code="${code}"] ${tid('yp-item-name')}`))
await ann.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
await ann.click(tid('yp-recommend'))
await ann.waitForFunction(() => document.querySelector('[data-testid=yp-recommend]')?.classList.contains('on'))
const words = `师傅很准时，清得很干净 ${stamp}`
await ann.fill(tid('yp-talk-input'), words)
await ann.click(tid('yp-talk-send'))
// writing asks for the community's first words once; the words stay
await gate(ann, `小安${stamp}`)
await ann.click(tid('yp-talk-send'))
// a new account's first comments wait for the platform
await ann.locator(tid('yp-talk-error')).or(ann.locator(tid('yp-comment'), { hasText: words })).first().waitFor()
const held = (await api(admin, 'GET', '/admin/community/queue?status=open&kind=comment')).cases.find(c => JSON.stringify(c.content ?? {}).includes(words))
if (held) await api(admin, 'POST', `/admin/community/cases/${held.id}/decide`, { decision: 'keep' })
await ann.click(tid('yp-menu'))
await ann.click(tid('yp-report'))
await ann.waitForSelector(tid('yp-report-sheet'))
await ann.click(`${tid('yp-report-sheet')} [data-why=false_info]`)
await ann.fill(tid('yp-report-note'), '电话打过去说不是这家')
await shot(ann, 'yp-07-report')
await ann.click(tid('yp-report-go'))
await ann.locator(tid('yp-note'), { hasText: '平台会尽快看' }).waitFor()
step('she recommends it, writes a comment (the community\'s first words on the way) and reports it as false information')

await admin.click(tid('cyy-t-reported'))
await admin.locator(`${tid('cyy-row')}[data-code="${code}"]`).waitFor()
step('the platform\'s 举报 tab lists it')

// ---- the lister folds the comment, pauses it from 我的黄页 and back ----
await chen.reload()
const cm = chen.locator(tid('yp-comment'), { hasText: words })
await cm.waitFor()
await cm.locator(tid('yp-fold')).click()
await chen.locator(tid('yp-comment'), { hasText: words }).locator(tid('yp-unfold')).waitFor()
expect((await chen.innerText(tid('yp-entry'))).includes('1 人推荐'), 'her recommendation counts')
await shot(chen, 'yp-08-entry-mine')
await chen.goto(BASE + '/me/directory')
const mineRow = chen.locator(`${tid('yp-mine-row')}[data-code="${code}"]`)
await mineRow.waitFor()
expect((await mineRow.innerText()).includes('看了电话'), 'how many saw its number')
await mineRow.locator(tid('yp-mine-pause')).click()
await chen.locator(`${tid('yp-mine-row')}[data-code="${code}"][data-state=paused]`).waitFor()
await shot(chen, 'yp-09-mine')
await chen.locator(`${tid('yp-mine-row')}[data-code="${code}"]`).locator(tid('yp-mine-resume')).click()
await chen.locator(`${tid('yp-mine-row')}[data-code="${code}"][data-state=live]`).waitFor()
step('the lister folds her comment (never deletes it), sees who looked counted on 我的黄页, pauses it and takes it back')

// ---- the neighbour recommends a restaurant (推荐一家) ----
await ann.goto(BASE + '/directory')
await ann.waitForSelector(tid('yp-directory'))
await ann.click(tid('yp-home-add'))
await ann.waitForURL(u => u.pathname === '/directory/new')
await ann.waitForSelector(tid('yp-form'))
expect(await ann.locator(`${tid('yp-f-adds')}.on`).count() === 1, '推荐一家 chosen')
expect(await ann.isDisabled('[data-kind=person]'), 'a person\'s services are their own')
const shop = `老王川菜馆 ${stamp}`
const landline = `02 8${digits7()}`
await ann.selectOption(tid('yp-f-top'), 'food')
await ann.selectOption(tid('yp-f-cat'), 'chinese-restaurant')
await ann.fill(tid('yp-f-name'), shop)
await ann.fill(tid('yp-f-phone'), landline)
await ann.waitForTimeout(900)
await ann.click(tid('yp-f-next'))
await ann.click('[data-pm=shop]')
await ann.click(tid('yp-f-map'))
await ann.click(tid('pin-confirm') + ':not([disabled])')
await ann.fill(tid('yp-f-address'), 'Jupiter St, Makati')
await ann.click(tid('yp-f-next'))
await ann.waitForSelector(tid('yp-notes'))
expect((await ann.innerText(tid('yp-form'))).includes('未认领'), 'the preview says it is not the owner\'s')
await ann.check(tid('yp-notes-ok'))
await ann.click(tid('yp-f-publish'))
await ann.waitForURL(u => /^\/directory\/[A-Za-z0-9]{8}$/.test(u.pathname))
const shopCode = new URL(ann.url()).pathname.split('/')[2]
await letOut(shopCode)
await ann.goto(`${BASE}/directory/search?q=${encodeURIComponent(landline)}`)
await ann.waitForSelector(tid('yp-number'))
const found = ann.locator(`${tid('yp-item')}[data-code="${shopCode}"]`)
await found.waitFor()
await found.locator(tid('yp-item-unclaimed')).waitFor()
await shot(ann, 'yp-10-number-search')
step(`she recommends a restaurant (${shopCode}): 网友登记 · 未认领, and its number finds it`)

// ---- on a computer ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/directory')
await toMakati(pc, makati.id)
const sub = pc.locator(`${tid('yp-sub')}[data-cat=aircon]`)
await sub.waitFor()
expect(Number((await sub.innerText()).match(/\((\d+)\)/)?.[1]) >= 1, `the block counts it: ${await sub.innerText()}`)
await shot(pc, 'yp-11-pc-home')
await pc.fill(tid('yp-home-q'), `空调清洗 ${stamp}`)
await pc.press(tid('yp-home-q'), 'Enter')
await pc.waitForSelector(tid('yp-list-page'))
await pc.locator(`${tid('yp-item')}[data-code="${code}"]`).waitFor()
await shot(pc, 'yp-12-pc-search')
step('on a computer the blocks count it and the big search finds it')

// ---- read-only in the Philippines ----
await admin.click(tid('cyy-t-countries'))
const ph = admin.locator(`${tid('cyy-country-row')}[data-cc=PH]`)
await ph.waitFor()
await ph.locator(tid('cyy-mode')).selectOption('view')
await admin.locator(tid('cyy-note'), { hasText: '已保存' }).waitFor()
await shot(admin, 'yp-13-admin-countries')
await pc.goto(BASE + '/directory')
await pc.waitForSelector(tid('yp-view-only'))
expect(!(await pc.locator(tid('yp-new')).count()), 'no 登记一条 while read-only')
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
step('the platform makes it read-only in the Philippines and the channel says so')

expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('yp: all good')
})().catch(e => { console.error(e); process.exit(1) })
