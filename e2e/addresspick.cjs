// A new delivery address chosen on the map first (docs/ADDRESS_PICK_DESIGN.md),
// in a real browser with the stand-in map (GOOGLE_MAPS_API_KEY=stub):
//   ① a new address opens on its map; under it the places around the pin,
//     the address book's first (nearest first, with how far), Google's only
//     while the book has fewer than five, the pin's own street last; tapping
//     a place takes the pin to it, the list staying as it was;
//   ② typing turns the page into the search: the book's places first, then
//     Google's after "更多地点", the typed words marked; one picked goes back
//     to the map with it chosen, and confirming fills in the form;
//   - "地点位置不对？" sends a report, which the platform finds under
//     "待核对" on its address page and marks checked;
//   - on a computer the map stands beside the form.
// Usage: BASE_URL=http://localhost:8080 node e2e/addresspick.cjs
// (needs seed data and the API started with GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { addAddress } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const run = Date.now().toString(36).slice(-5).toUpperCase()
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }

async function context(viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return { ctx, page }
}

// ---- the platform puts two places near the store in the address book ----
const { ctx: actx, page: admin } = await context({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const store = (await (await admin.request.get(BASE + '/api/v1/stores/makati')).json()).branch
// about 55 m north of the store, and about 130 m east of it
const garden = { name: `PK${run} Garden`, lat: +(store.lat + 0.0005).toFixed(6), lng: store.lng }
const court = { name: `PK${run} Court`, lat: store.lat, lng: +(store.lng + 0.0012).toFixed(6) }
for (const p of [garden, court]) {
  const r = await admin.request.post(BASE + '/api/v1/admin/addresses', { headers: H, data: {
    country_code: 'PH', country: 'Philippines', province: 'Metro Manila', city: 'Makati',
    line: `${p.name}, ${p.lat > store.lat ? '8' : '9'} Ayala Ave, Makati`, place_name: p.name, lat: p.lat, lng: p.lng } })
  if (!r.ok()) throw new Error('adding to the book: ' + r.status() + ' ' + await r.text())
  p.id = (await r.json()).id
}
step('the platform has two places near the store in its address book')

// ---- ① a new address opens on its map ----
const { ctx, page } = await context({ width: 390, height: 844 })
await page.goto(BASE + '/s/makati')
await page.click('.item .stepper button.fill')
await page.click('.bottombar .btn.primary')
await page.waitForURL(u => u.pathname === '/account/login')
await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await page.check(tid('login-agree'))
await page.click(tid('login-send'))
await page.waitForSelector('.co[data-ready]')
const form = page.locator(tid('address-form'))
if (!(await form.isVisible())) await page.click(tid('checkout-address') + '[data-empty]')
await form.waitFor()
// the map, not the form: nothing was tapped to open it
await page.waitForSelector(tid('pin-confirm'))
expect(await page.locator(tid('pin-confirm')).isVisible(), true, 'a new address opens on its map')
expect((await page.locator('.pk-head b').innerText()).trim(), '新增收货地址', 'the title')
await page.locator(tid('pin-tip') + ':has-text("具体哪栋楼")').waitFor()
const row = (name) => page.locator(`${tid('pin-list')} ${tid('pin-place')}:has-text("${name}")`)
await row(garden.name).waitFor()
await row(court.name).waitFor()
expect(await row(garden.name).getAttribute('data-book'), String(garden.id), 'the book\'s place carries its id')
const names = await page.locator(`${tid('pin-list')} ${tid('pin-place')} .nm`).allInnerTexts()
if (names.indexOf(garden.name) > names.indexOf(court.name)) throw new Error('nearest first: ' + names.join(' | '))
if (!/5\d 米/.test(await row(garden.name).locator('.d').innerText())) throw new Error('how far: ' + await row(garden.name).innerText())
if (!/1[23]\d 米/.test(await row(court.name).locator('.d').innerText())) throw new Error('how far: ' + await row(court.name).innerText())
// the pin's own row is last, with the street it stands on
const pinRow = page.locator(`${tid('pin-list')} ${tid('pin-place')}.pinrow`)
await pinRow.locator(':text("Stub St")').waitFor()
expect(await page.locator(`${tid('pin-list')} ${tid('pin-place')}`).last().evaluate(e => e.classList.contains('pinrow')), true, 'the pin\'s own row is last')
// a place within 150 m is chosen by itself
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on`).waitFor()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.waitForSelector(`${tid('pin-result')}[data-state=in]`)
await page.screenshot({ path: `${SHOTS}/ap1-map-nearby.png` })
step('a new address opens on its map, the book\'s places nearest first with how far, the pin\'s street last, one chosen')

// tapping a place takes the pin to it; the list stays as it was
await row(court.name).click()
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("${court.name}")`).waitFor()
await page.locator(`${tid('pin-bubble')}:has-text("${court.name}")`).waitFor()
await pinRow.locator(`:text("Stub St ${court.lat.toFixed(4)}, ${court.lng.toFixed(4)}")`).waitFor()
await row(garden.name).waitFor()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.screenshot({ path: `${SHOTS}/ap2-chose-place.png` })
step('tapping a place takes the pin to it, the list staying as it was')

// ② the search: the book first, Google's after "更多地点"
await page.fill(tid('pin-search'), `PK${run}`)
const results = page.locator(`${tid('pin-results')} ${tid('pin-place')}`)
await page.waitForSelector(tid('pin-more-head'))
await page.waitForSelector(tid('pin-google'))
expect((await page.locator('.pk-head b').innerText()).trim(), '搜索地址', 'the title while searching')
const found = await results.evaluateAll(rs => rs.map(r => ({ name: r.querySelector('.nm').textContent, own: r.hasAttribute('data-own') })))
const firstGoogle = found.findIndex(r => !r.own)
if (firstGoogle < 2 || found.slice(0, firstGoogle).some(r => !r.name.startsWith(`PK${run} `)) || found.slice(firstGoogle).some(r => r.own))
  throw new Error('the book first, then Google: ' + JSON.stringify(found))
for (const n of [garden.name, court.name]) if (!found.slice(0, firstGoogle).some(r => r.name === n)) throw new Error(`${n} is not among the book's: ` + JSON.stringify(found))
expect(await results.nth(firstGoogle).locator('mark').first().innerText(), `PK${run}`, 'the typed words are marked')
await page.screenshot({ path: `${SHOTS}/ap3-search.png` })
step('typing lists the book\'s places first and Google\'s after "更多地点", the typed words marked')

// one of Google's picked: back to the map, chosen and first
const mall = `PK${run} Mall`
await page.click(`${tid('pin-results')} ${tid('pin-place')}:has-text("${mall}")`)
await page.waitForSelector(tid('pin-results'), { state: 'detached' })
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("${mall}")`).waitFor()
expect((await page.locator(`${tid('pin-list')} ${tid('pin-place')} .nm`).first().innerText()).trim(), mall, 'the place picked in the search is listed first')
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.locator(`${tid('af-place')} b:has-text("${mall}")`).waitFor()
expect(await page.locator(tid('pin-confirm')).isVisible(), false, 'the map closes once confirmed')
await page.screenshot({ path: `${SHOTS}/ap4-form.png` })
await addAddress(page, { name: '林小姐', unit: '18B' })
await page.locator(`${tid('checkout-address')}:has-text("${mall}")`).waitFor()
step('a place picked in the search goes back to the map chosen; confirming fills in the form and the address is saved')

// leaving the map of a new address before choosing leaves the new address
await page.click(tid('checkout-address'))
await page.waitForSelector(tid('address-sheet'))
await page.click(tid('address-new'))
await page.waitForSelector(tid('pin-confirm'))
await page.click(tid('pin-back'))
await page.waitForSelector(tid('address-form'), { state: 'detached' })
step('"back" on the map of a new address leaves the new address')

// ---- "地点位置不对？" ----
await page.click(tid('address-new'))
await row(garden.name).waitFor()
await page.click(tid('pin-report'))
await page.waitForSelector(tid('pin-report-sheet'))
await page.click(`${tid('pin-report-place')}:has-text("${garden.name}")`)
await page.click(`${tid('pin-report-sheet')} label:has(input[value=name])`)
await page.fill(tid('pin-report-note'), `楼名写错了 ${run}`)
await page.screenshot({ path: `${SHOTS}/ap5-report.png` })
await page.click(tid('pin-report-send'))
await page.waitForSelector(tid('pin-report-thanks'))
await page.waitForSelector(tid('pin-report-sheet'), { state: 'detached' })
step('a customer tells the platform a place is wrong')

// ---- the platform's "to check" ----
await admin.goto(BASE + '/admin/addresses')
await admin.waitForSelector(tid('address-book'))
await admin.waitForSelector(tid('ab-row'))
const filtered = admin.waitForResponse(r => /\/api\/v1\/admin\/addresses\?.*check=1/.test(r.url()))
await admin.check(tid('ab-check'))
await filtered
await admin.waitForTimeout(200)
const mine = admin.locator(`${tid('ab-row')}:has-text("${garden.name}")`)
await mine.locator(`${tid('ab-reports')}:has-text("1")`).waitFor()
expect(await admin.locator(`${tid('ab-row')}:has-text("${court.name}")`).count(), 0, 'a place nobody reported is not to check')
await mine.locator(tid('ab-reports')).click()
await admin.waitForSelector(tid('ab-report-sheet'))
await admin.locator(`${tid('ab-report')}:has-text("楼名写错了 ${run}")`).waitFor()
await admin.screenshot({ path: `${SHOTS}/ap6-admin-check.png` })
await admin.click(tid('ab-checked'))
await admin.waitForSelector(tid('ab-report-sheet'), { state: 'detached' })
await mine.waitFor({ state: 'detached' })
step('the platform finds the report under "待核对" and marks the place checked')

// ---- on a computer the map stands beside the form ----
await page.setViewportSize({ width: 1280, height: 800 })
await page.reload()
await page.waitForSelector('.co[data-ready]')
await page.click(tid('checkout-address'))
await page.waitForSelector(tid('address-sheet'))
await page.click(tid('address-new'))
await row(garden.name).waitFor()
const [map, name] = [await page.locator(tid('picker')).boundingBox(), await page.locator(tid('af-name')).boundingBox()]
if (!map || !name || map.x < name.x + name.width) throw new Error(`the map beside the form: map ${JSON.stringify(map)}, name ${JSON.stringify(name)}`)
await page.screenshot({ path: `${SHOTS}/ap7-pc.png` })
step('on a computer the map stands beside the form')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
await ctx.close(); await actx.close()
await browser.close()
console.log('addresspick: all steps passed')

})().catch(e => { console.error(e); process.exit(1) })
