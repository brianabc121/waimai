// 房屋 第三批① in a real browser (docs/HOMES_DESIGN.md §23.8): a lister puts
// a flat up in a condominium in Makati; with four more in the building and a
// house without one (written straight into the database), a reader on a
// computer sees the building as one point on the map, "5 套 · ₱30k–60k", and
// the house as a 500 m circle; the building's page gives the asking prices of
// each kind (中间价 from three on), the flat's page says how many like it are
// asked for in the building. On a computer too the map is a tap away
// (2026-12-29, docs/HOMES_DESIGN.md §24): the homes are tiles until 地图 puts
// the map on their right. Zoomed in on the building, 搜这一片 lists only
// its homes. The reader keeps 公司 among the places they often go: the order
// 离公司近 and the cards say how far. On a phone the map is a tap away. The
// platform renames the building with an alias and merges a second one into
// it: the old page follows.
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-map.cjs   (needs seed data, OTP_DEV_ECHO=true, GOOGLE_MAPS_API_KEY=stub and DATABASE_URL)
const { chromium } = require('playwright')
const { backKept, patientReads } = require('./lib.cjs')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-qAtc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
// the condominium, away from where the other scripts put their homes
const TOWER = { latitude: 14.5652, longitude: 121.0362 }
async function open(viewport = { width: 390, height: 844 }, geolocation = MAKATI) {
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
const word = `Edades${stamp}`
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
async function picture(page, n, name = 'room.png') {
  const b64 = await page.evaluate(([seed, k]) => {
    const c = document.createElement('canvas'); c.width = 800; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = `hsl(${(seed + k * 97) % 360} 30% 88%)`; g.fillRect(0, 0, 800, 600)
    for (let i = 0; i < 16; i++) { g.fillStyle = `hsl(${(seed * 31 + k * 13 + i * 47) % 360} 60% 50%)`; g.fillRect((seed * 11 + k * 29 + i * 83) % 700, (seed * 5 + k * 17 + i * 61) % 500, 90, 90) }
    return c.toDataURL('image/png').split(',')[1]
  }, [stamp + 13, n])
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
async function search(page, q) {
  const box = page.locator(`${tid('homes-search')}:visible`)
  const done = page.waitForResponse(r => /\/api\/v1\/homes\/(list|map)\?/.test(r.url()) && r.url().includes(encodeURIComponent(q)))
  await box.fill(q)
  await box.press('Enter')
  await done
  await page.waitForTimeout(500)
}
const cards = (page) => page.locator(`${tid('homes-list')} ${tid('home-card')}`).evaluateAll(es => es.map(e => e.getAttribute('data-code')))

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

// ---- a lister puts a one-bedroom flat up in the condominium ----
const lin = await open(undefined, TOWER)
await lin.goto(BASE + '/homes')
await toMakati(lin, makati.id)
await lin.click(tid('homes-new'))
await signIn(lin)
await lin.waitForURL(u => u.pathname === '/homes/new')
await gate(lin, `郑房东${stamp}`)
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
const building = `Rockwell ${word}`
await lin.fill(tid('home-f-building'), building)
await lin.fill(tid('home-f-area'), 'Rockwell Center')
await lin.fill(tid('home-f-beds'), '1')
await lin.fill(tid('home-f-baths'), '1')
await lin.fill(tid('home-f-size'), '40')
await lin.click(`${tid('home-f-furnish')}[data-furnish=full]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await lin.fill(tid('home-f-price'), '30000')
await lin.selectOption(tid('home-f-advance'), '1')
await lin.selectOption(tid('home-f-deposit'), '2')
await lin.selectOption(tid('home-f-fee-assoc'), 'in')
await lin.fill(tid('home-f-title'), `${word} 一房 走路到商场`)
await lin.fill(tid('home-f-intro'), '楼下就是商场，门口有班车。')
await lin.fill(tid('home-f-phone'), '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'))
await lin.waitForSelector(tid('home-notes'))
await lin.check(tid('home-notes-ok'))
await lin.click(tid('home-f-publish'))
await lin.waitForURL(u => /^\/homes\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(lin.url()).pathname.split('/')[2]
const pending = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${code}`)).homes.find(h => h.code === code)
expect(pending && pending.case_id, `${code} waits with a case`)
await api(admin, 'POST', `/admin/community/cases/${pending.case_id}/decide`, { decision: 'keep' })
const [hid, bid1, bcode] = sql(`SELECT h.id, h.building_id, b.code FROM house_listings h JOIN house_buildings b ON b.id = h.building_id WHERE h.code = '${code}'`).split('|')
expect(bid1 && /^[A-Za-z0-9]{8}$/.test(bcode), `${code} is in a building of its own: ${bid1} ${bcode}`)
step(`a lister puts ${code} up in ${building} (₱30,000, one bedroom); the platform lets it out and it is in building ${bcode}`)

// ---- more in the building, and a house with none (written straight in) ----
const cols = sql(`SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name = 'house_listings' AND column_name <> 'id'`).split(',')
const newCode = () => 'M' + Math.random().toString(36).slice(2, 9).toUpperCase().padEnd(7, 'X')
function clone(set) {
  const c = newCode()
  const vals = cols.map(k => k === 'code' ? `'${c}'` : k === 'idem_key' ? `''` : k in set ? set[k] : k)
  sql(`INSERT INTO house_listings (${cols.join(',')}) SELECT ${vals.join(',')} FROM house_listings WHERE id = ${hid}`)
  return c
}
const same = [32000, 34000, 38000].map((p, i) => clone({ price: p * 100, title: `'${word} 一房 #${i + 2}'`, first_published_at: 'now()', published_at: 'now()' }))
const twoBed = clone({ price: 6000000, beds: 2, size_sqm: 72, title: `'${word} 两房 看江景'`, published_at: 'now()' })
const lone = clone({
  price: 2000000, building: `''`, building_id: 'NULL', tower: `''`, kind: `'whole'`, title: `'${word} 独栋小屋 带院子'`, published_at: 'now()',
  lat: TOWER.latitude + 0.012, lng: TOWER.longitude, shown_lat: TOWER.latitude + 0.012, shown_lng: TOWER.longitude,
})
step(`three more one-bedroom flats (₱32,000, ₱34,000, ₱38,000) and a two-bedroom (₱60,000) in the building, a house with none 1.3 km north (${lone})`)

// ---- a reader on a computer: tiles and no map; 地图: the building is one point, the house a circle ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/homes')
await toMakati(pc, makati.id)
await search(pc, word)
await pc.locator(`${tid('homes-list')} ${tid('home-card')}[data-code="${lone}"]`).waitFor()
expect(!(await pc.locator(tid('homes-map-box')).count()), 'no map on a computer until it is asked for')
const tiles = await pc.locator(`${tid('homes-list')} ${tid('home-card')}`).evaluateAll(es => es.slice(0, 3).map(e => Math.round(e.getBoundingClientRect().top)))
expect(tiles.length === 3 && new Set(tiles).size === 1, `three homes a row: ${tiles}`)
await shot(pc, 'homes-map-00-tiles')
await pc.click(tid('homes-map-toggle'))
await pc.waitForSelector(tid('homes-map-box'))
const pin = pc.locator(`${tid('homes-map-pin')}[data-building="${bcode}"]`)
await pin.waitFor()
const pinText = (await pin.textContent()).trim()
expect(pinText === '5 套 · ₱30k–60k', `the building's point: ${pinText}`)
const area = pc.locator(`${tid('homes-map-area')}[data-code="${lone}"]`)
expect(await area.count() === 1 && (await area.textContent()).trim() === '₱20k', 'the house is a circle with its price')
expect((await pc.locator(tid('homes-map-note')).innerText()).includes('500 米'), 'the map says why the house is a circle')
expect((await cards(pc)).length === 6, 'the list has all six')
await shot(pc, 'homes-map-01-pc')
await pin.click()
const mc = pc.locator(tid('homes-map-card'))
await mc.waitFor()
const mcText = await mc.innerText()
expect(mcText.includes(building) && mcText.includes('5 套') && mcText.includes('₱30,000') && mcText.includes('₱60,000') && mcText.includes('/月'), `the building's card: ${mcText}`)
await shot(pc, 'homes-map-02-card')
step(`a computer: three tiles a row and no map; 地图: ${bcode} one point "${pinText}", ${lone} a 500 m circle "₱20k"; its card says 5 套 and their rents`)

// ---- 搜这一片: zoomed in on the building, only its homes ----
const pb = await pin.boundingBox()
await pc.mouse.move(pb.x + pb.width / 2, pb.y + pb.height + 4)
for (let i = 0; i < 3; i++) { await pc.mouse.wheel(0, -120); await pc.waitForTimeout(150) }
await pc.click(tid('homes-map-here'))
await pc.waitForSelector(tid('homes-box'))
await pc.waitForFunction(() => document.querySelectorAll('[data-testid=homes-list] [data-testid=home-card]').length === 5)
const boxed = await cards(pc)
expect(!boxed.includes(lone) && boxed.includes(code) && boxed.includes(twoBed), `this part of the map: the building's homes, not the house: ${boxed}`)
await shot(pc, 'homes-map-03-here')
await pc.click(tid('homes-box'))
await pc.waitForSelector(tid('homes-box'), { state: 'detached' })
await pc.waitForFunction(() => document.querySelectorAll('[data-testid=homes-list] [data-testid=home-card]').length === 6)
step('zoomed in, 搜这一片 lists the building\'s five and not the house; ✕ gives all six back')

// ---- the building's page: what each kind asks ----
await pin.click()
await pc.click(tid('homes-map-building'))
await pc.waitForURL(u => u.pathname === `/homes/b/${bcode}`)
await pc.waitForSelector(tid('building-page'))
expect((await pc.locator(tid('building-name')).innerText()).includes(building), 'the building page has its name')
expect((await pc.locator(tid('building-rent')).innerText()).includes('在租 5 套'), 'five to rent')
const one = pc.locator(`${tid('building-range')}[data-beds="1"]`)
const oneText = await one.innerText()
expect(await one.getAttribute('data-n') === '4' && oneText.includes('₱30,000') && oneText.includes('₱38,000') && oneText.includes('中间价 ₱33,000'), `one bedroom: ${oneText}`)
const two = pc.locator(`${tid('building-range')}[data-beds="2"]`)
const twoText = await two.innerText()
expect(await two.getAttribute('data-n') === '1' && twoText.includes('₱60,000') && !twoText.includes('中间价'), `two bedrooms, no middle under three: ${twoText}`)
expect((await pc.locator(`${tid('building-homes')} ${tid('home-card')}`).count()) === 5, 'its five homes')
await pc.waitForSelector(tid('building-map'))
await shot(pc, 'homes-map-04-building')
step(`${bcode}'s page: 在租 5 套, one bedroom ×4 ₱30,000–₱38,000 中间价 ₱33,000, two bedrooms ×1 ₱60,000 with no middle`)

// ---- 返回 on a computer: a home back to its building, the building to the map it was opened from ----
const inB = pc.locator(`${tid('building-homes')} ${tid('home-card')}`).first()
await backKept(pc, { card: inB, link: inB.locator(tid('home-card-title')), over: 'home-page' })
const overB = [await pc.locator(tid('page-back')).boundingBox(), await pc.locator(tid('building-page')).boundingBox()]
expect(Math.abs(overB[0].x - overB[1].x) < 2 && overB[0].y + overB[0].height <= overB[1].y, `返回 over the building's page: ${JSON.stringify(overB)}`)
await pc.click(tid('page-back'))
await pc.waitForURL(u => u.pathname === '/homes')
await pc.waitForSelector(tid('homes-map-box'))
expect((await cards(pc)).length === 6, 'the list as it was: the words searched, all six, the map open')
step('返回 on a computer: from a home to its building, from the building to the list with its map and its search')

// ---- the flat's page: how many like it in the building ----
await pc.goto(BASE + `/homes/${code}`)
const sameLine = pc.locator(tid('home-same'))
await sameLine.waitFor()
const sameText = await sameLine.innerText()
expect(sameText.includes('同楼盘同户型在租 4 套') && sameText.includes('₱30,000–₱38,000') && sameText.includes('中间价 ₱33,000') && sameText.includes('挂牌价'), `the same line: ${sameText}`)
expect(await pc.locator(tid('home-building')).getAttribute('href') === `/homes/b/${bcode}`, 'the home links its building')
await sameLine.evaluate(e => e.scrollIntoView({ block: 'center' }))
await shot(pc, 'homes-map-05-same')
await pc.goto(BASE + `/homes/${twoBed}`)
await pc.waitForSelector(tid('home-where'))
expect(await pc.locator(tid('home-same')).count() === 0, 'one two-bedroom alone: no line')
step(`${code}: 同楼盘同户型在租 4 套：₱30,000–₱38,000，中间价 ₱33,000 (asking prices); the two-bedroom alone says nothing`)

// ---- places one often goes: 公司 ----
const ann = await open({ width: 390, height: 844 })
await ann.goto(BASE + '/account/login?next=%2Fhomes')
await ann.fill(tid('login-phone'), phone())
await ann.check(tid('login-agree'))
await ann.click(tid('login-send'))
await ann.waitForURL(u => u.pathname === '/homes')
await toMakati(ann, makati.id)
await ann.click(tid('homes-places'))
await ann.waitForSelector(tid('homes-places-sheet'))
await ann.click(`${tid('homes-place')}[data-slot="1"] ${tid('homes-place-add')}`)
await ann.click(`${tid('homes-place-label')}[data-label=work]`)
await ann.click(tid('homes-place-pick'))
await ann.click(tid('pin-confirm') + ':not([disabled])')
await ann.waitForSelector(tid('homes-place-at'))
await ann.click(tid('homes-place-save'))
await ann.waitForSelector(`${tid('homes-place')}[data-slot="1"] ${tid('homes-place-name-shown')}`)
expect((await ann.locator(`${tid('homes-place')}[data-slot="1"]`).innerText()).includes('公司'), 'slot 1 is 公司')
await shot(ann, 'homes-map-06-places')
await ann.locator(`${tid('homes-places-sheet')} .sheet-head button`).click()
await ann.waitForSelector(tid('homes-places-sheet'), { state: 'detached' })
const sorted = ann.waitForResponse(r => r.url().includes('/api/v1/homes/list?') && r.url().includes('from=1'))
await ann.selectOption(`${tid('homes-sort')}:visible`, 'near1')
await sorted
await search(ann, word)
await ann.waitForFunction(() => [...document.querySelectorAll('[data-testid=home-card-where]')].some(e => e.textContent.includes('离公司')))
const where = await ann.locator(`${tid('home-card')}[data-code="${code}"] ${tid('home-card-where')}`).innerText()
expect(/离公司 [\d.]+ (公里|米)/.test(where), `the card says how far from work: ${where}`)
const order = await cards(ann)
expect(order.indexOf(lone) > order.indexOf(code), `nearest to work first, the house 1.3 km further: ${order}`)
await shot(ann, 'homes-map-07-near')
await ann.goto(BASE + `/homes/${code}`)
const pl = ann.locator(tid('home-places'))
await pl.waitFor()
expect(/离公司 [\d.]+ (公里|米)/.test(await pl.innerText()) && (await pl.innerText()).includes('直线距离'), `the home says how far, in a straight line: ${await pl.innerText()}`)
step(`a reader keeps 公司; 离公司近 orders the homes, the cards and the home say "${where.replace('📍', '').trim()}"`)

// ---- on a phone the map is a tap away ----
await ann.goto(BASE + '/homes')
await ann.waitForSelector(tid('homes-list'), { state: 'attached' })
await search(ann, word)
await ann.click(tid('homes-map-toggle'))
await ann.waitForSelector(`${tid('homes-map-phone')} ${tid('homes-map-pin')}`)
expect(await ann.locator(tid('homes-list')).isHidden(), 'the map in place of the list')
await shot(ann, 'homes-map-08-phone')
await ann.click(tid('homes-map-toggle'))
await ann.waitForSelector(tid('homes-map-phone'), { state: 'detached' })
step('on a phone 地图 shows the map in place of the list, 列表 gives it back')

// ---- a city's address, as search engines are given it (§23.9) ----
// someone far from Makati opens /homes/rent/ph/<makati>/1br from a search:
// that city, 租房 and one bedroom chosen; another tab keeps the city and the bedrooms
const cityUrl = `/homes/rent/ph/${makati.slug}/1br`
const first = await (await fetch(BASE + cityUrl)).text()
expect(first.includes(`<link rel="canonical" href="`) && first.includes(`${cityUrl}"`) && first.includes('Makati'), 'the city page comes with its address and its first screen')
const far = await open({ width: 1440, height: 900 }, { latitude: 10.3157, longitude: 123.8854 })
const asked = far.waitForResponse(r => /\/api\/v1\/homes\/list\?/.test(r.url()) && r.url().includes(`plaza=${makati.id}`))
await far.goto(BASE + cityUrl)
const listUrl = (await asked).url()
expect(listUrl.includes('tab=rent') && listUrl.includes('beds=1'), `the list asked is Makati's one-bedroom homes to rent: ${listUrl}`)
await far.waitForSelector(tid('homes-list'))
await search(far, word)
const oneBed = await cards(far)
expect(oneBed.includes(code) && same.every(c => oneBed.includes(c)) && !oneBed.includes(twoBed), `one bedroom: ${oneBed}`)
expect((await far.locator(`${tid('homes-f-beds')}:visible`).first().innerText()).includes('1 房'), 'the bedrooms filter says 1 房')
expect((await far.locator(`${tid('homes-loc')}:visible`).first().innerText()).includes('Makati'), 'the city is Makati')
await far.click(`${tid('homes-tab')}[data-tab="sale"]:visible`)
await far.waitForURL(u => u.pathname === `/homes/sale/ph/${makati.slug}/1br`)
await shot(far, 'homes-map-09-city')
step(`${cityUrl} from a search far away: Makati, 租房, 1 房 chosen (${oneBed.length} homes, not the two-bedroom); 买房 goes to /homes/sale/ph/${makati.slug}/1br`)

// ---- the platform renames the building and merges a second one into it ----
// (the same tower, written as another building by someone: straight in)
const second = sql(`INSERT INTO house_buildings (code, country_code, plaza_id, name, keys, area, lat, lng)
  SELECT 'N' || upper(substr(md5(random()::text), 1, 7)), country_code, plaza_id, 'Edades Tower ${stamp}', ARRAY['edades tower ${stamp}'], area, lat + 0.0008, lng
  FROM house_buildings WHERE id = ${bid1} RETURNING id || '|' || code`).split('|')
const inSecond = clone({ price: 3600000, building: `'Edades Tower ${stamp}'`, building_id: second[0], title: `'${word} 一房 另一个名字'`, published_at: 'now()' })
await admin.goto(BASE + '/admin/community/homes')
await admin.click(tid('cyh-t-buildings'))
await admin.waitForSelector(tid('cyh-buildings'))
await admin.fill(tid('cyb-q'), word)
const row = admin.locator(`${tid('cyb-row')}[data-code="${bcode}"]`)
await row.waitFor()
await row.locator(tid('cyb-rename')).click()
await admin.fill(tid('cyb-alias'), `Edades Tower ${stamp}`)
await admin.click(tid('cyb-name-save'))
await admin.waitForSelector(tid('cyb-note'))
await admin.fill(tid('cyb-q'), `Edades Tower ${stamp}`)
const row2 = admin.locator(`${tid('cyb-row')}[data-code="${second[1]}"]`)
await row2.waitFor()
await row2.locator(tid('cyb-merge')).click()
await admin.fill(tid('cyb-into'), bcode)
await admin.click(tid('cyb-merge-go'))
await admin.locator(tid('cyb-note'), { hasText: '已合并' }).waitFor()
await admin.waitForSelector(`${tid('cyb-row')}[data-code="${second[1]}"]`, { state: 'detached' })
await admin.check(`${tid('cyh-buildings')} input[type=checkbox]`)
await admin.waitForSelector(`${tid('cyb-row')}[data-code="${second[1]}"][data-merged="${bcode}"]`)
await shot(admin, 'homes-map-09-admin')
await pc.goto(BASE + `/homes/b/${second[1]}`)
await pc.waitForURL(u => u.pathname === `/homes/b/${bcode}`)
await pc.waitForSelector(tid('building-page'))
expect((await pc.locator(tid('building-alias')).innerText()).includes(`Edades Tower ${stamp}`), 'the alias shows')
expect((await pc.locator(tid('building-rent')).innerText()).includes('在租 6 套'), 'six to rent once merged')
expect(sql(`SELECT building_id FROM house_listings WHERE code = '${inSecond}'`) === bid1, 'the home moved to the building')
step(`the platform gives ${bcode} the alias "Edades Tower ${stamp}" and merges ${second[1]} into it: the old page goes to ${bcode}, 在租 6 套`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('homes-map: all steps passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
