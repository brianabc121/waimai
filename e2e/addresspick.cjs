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
//   - a pasted message read by the server; "识别得不对" sends it to the
//     platform, which makes it one of its cases on "粘贴识别";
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

// ② the search: the book first, Google's after "更多地点"; a unit typed with the
// place is marked, left out of the book's search, and Google is asked for all of it
// (docs/ADDRESS_UNIT_DESIGN.md §6, §22; the stand-in names its places by what it was asked)
await page.fill(tid('pin-search'), `4001 PK${run}`)
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4001', 'the unit marked in the search box')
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
if (!found.slice(firstGoogle).some(r => r.name === `4001 PK${run} Mall`)) throw new Error('Google is asked for all that was typed, the unit too: ' + JSON.stringify(found))
await page.screenshot({ path: `${SHOTS}/ap3-search.png` })
step('typing lists the book\'s places first and Google\'s after "更多地点", the typed words marked; the unit typed is marked, Google asked for all of it')

// one of Google's picked: back to the map, chosen and first
const mall = `PK${run} Mall`
await page.click(`${tid('pin-results')} ${tid('pin-place')}:has-text("${mall}")`)
await page.waitForSelector(tid('pin-results'), { state: 'detached' })
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("${mall}")`).waitFor()
expect((await page.locator(`${tid('pin-list')} ${tid('pin-place')} .nm`).first().innerText()).trim(), mall, 'the place picked in the search is listed first, without the unit it was asked with')
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.locator(`${tid('af-place')} b:has-text("${mall}")`).waitFor()
expect(await page.locator(tid('pin-confirm')).isVisible(), false, 'the map closes once confirmed')
expect(await page.inputValue(tid('af-unit')), '4001', 'the unit typed in the search is in the unit box')
await page.waitForSelector(tid('af-got-unit'))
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

// ---- ③ the form: people offered from the customer's own addresses (section 8) ----
const HC = { 'X-Requested-With': 'waimai-web' }
const near = { place_name: 'Seed Tower', place_address: '1 Seed St', place_id: '', lat: store.lat, lng: store.lng, unit: '1A', note: '', wechat: '', telegram: '', line: '', whatsapp: '', label: '', is_default: false }
for (const [name, title, phone] of [['陈志明', 'mr', '+639175550123'], ['陈志明先生', 'mr', '+639982104567'], ['Lisa Wong', 'ms', '+639178882468']]) {
  const r = await page.request.post(BASE + '/api/v1/customer/addresses', { headers: HC, data: { ...near, contact_name: name, title, phone } })
  if (!r.ok()) throw new Error('saving an address: ' + r.status() + ' ' + await r.text())
}
await page.reload()
await page.waitForSelector('.co[data-ready]')
await page.click(tid('checkout-address'))
await page.waitForSelector(tid('address-sheet'))
await page.waitForFunction(() => document.querySelectorAll('[data-testid=address-row]').length >= 4)
await page.click(tid('address-new'))
await page.click(tid('pin-confirm') + ':not([disabled])')
// the small map of the place, the unit reminded, "for the rider" folded
await page.waitForSelector(tid('af-mini'))
await page.locator(`${tid('af-mini')} :text("骑手将送到这里")`).waitFor()
await page.waitForSelector(tid('af-unit-remind'))
expect(await page.locator(tid('af-note')).count(), 0, '"for the rider" starts folded on a new address')
expect(await page.locator(tid('af-extra')).getAttribute('aria-expanded'), 'false', 'folded')
// "save" can always be pressed: what is missing is said and marked
await page.fill(tid('af-name'), '')
await page.click(tid('af-save'))
await page.locator(`${tid('af-error')}:has-text("还有 2 项没填")`).waitFor()
await page.locator('.af-row.miss:has([data-testid=af-unit])').waitFor()
await page.locator('.af-row.miss:has([data-testid=af-name])').waitFor()
await page.screenshot({ path: `${SHOTS}/ap8-form-missing.png` })
step('the form: a small map of the place, the unit reminded, "for the rider" folded; saving with gaps says which and marks them')

await page.click(tid('af-name'))
const people = page.locator(tid('af-people'))
await people.waitFor()
// 陈志明 and 陈志明先生 (both Mr) are one person with two numbers; nobody else's contacts
const groups = await people.locator(tid('af-person')).evaluateAll(gs => gs.map(g => [g.querySelector('.pn b').textContent, g.querySelectorAll('[data-testid=af-person-phone]').length]))
const chen = groups.find(g => g[0].startsWith('陈志明'))
if (!chen || chen[1] !== 2 || groups.filter(g => g[0].startsWith('陈志明')).length !== 1) throw new Error('people: ' + JSON.stringify(groups))
if (!groups.some(g => g[0] === 'Lisa Wong') || groups.length !== 3) throw new Error('people: ' + JSON.stringify(groups))
await page.locator(`${tid('af-person-phone')} .lg:has-text("登录手机号")`).first().waitFor()
await page.screenshot({ path: `${SHOTS}/ap9-contacts.png` })
await page.type(tid('af-name'), '陈')
await page.waitForFunction(() => document.querySelectorAll('[data-testid=af-person]').length === 1)
await people.locator(`${tid('af-person-phone')}:has-text("998 210 4567")`).click()
await people.waitFor({ state: 'detached' })
expect(await page.inputValue(tid('af-name')), '陈志明先生', 'the name, as last written')
expect((await page.inputValue(tid('af-phone'))).replace(/\D/g, ''), '9982104567', 'that number')
expect(await page.evaluate(() => document.activeElement?.getAttribute('data-testid')), 'af-unit', 'on to the unit')
step('the name box offers the people of the customer\'s own addresses, one person with two numbers; a number fills in both')

await page.click(tid('af-phone'))
const phones = page.locator(tid('af-phones'))
await phones.waitFor()
const listed = await phones.locator(tid('af-phone-row')).allInnerTexts()
if (!/998 210 4567/.test(listed[0]) || !/917 555 0123/.test(listed[1]) || !listed.some(x => /917 888 2468[\s\S]*Lisa Wong/.test(x))) throw new Error('numbers: ' + JSON.stringify(listed))
await phones.locator(':text("陈志明先生的号码")').waitFor()
await page.screenshot({ path: `${SHOTS}/ap10-phones.png` })
await phones.locator(`${tid('af-phone-row')}:has-text("917 888 2468")`).click()
expect((await page.inputValue(tid('af-phone'))).replace(/\D/g, ''), '9178882468', 'the number')
expect(await page.inputValue(tid('af-name')), '陈志明先生', 'the name stays')
step('the phone box offers the named person\'s numbers first, then the others with whose they are; a number changes only the number')

// ---- paste a message (section 9), read by the server (docs/ADDRESS_PASTE_DESIGN.md) ----
const pasted = `王小虎 0917 123 4567\n${garden.name}, 12楼1203室\n到楼下打电话`
await page.click(tid('af-paste-btn'))
await page.waitForSelector(tid('af-paste-text'))   // reading the clipboard is not allowed here: the box
await page.fill(tid('af-paste-text'), pasted)
await page.click(tid('af-paste-go'))   // the name and number filled in already: "replace?" is accepted
await page.locator(`${tid('af-info')}:has-text("已识别")`).waitFor()
const sheet = page.locator(tid('paste-sheet'))
await sheet.waitFor()
const part = (kind) => sheet.locator(`${tid('paste-part')}[data-kind=${kind}]`)
expect((await part('name').innerText()).trim(), '王小虎', 'the name in blue')
expect((await part('phone').innerText()).trim(), '0917 123 4567', 'the number in green')
expect((await part('unit').innerText()).trim(), '12楼1203室', 'the unit in gold')
expect((await part('note').innerText()).trim(), '到楼下打电话', 'the note in grey')
if (!(await part('address').first().innerText()).includes(garden.name)) throw new Error('the address in red: ' + await part('address').first().innerText())
// the form is filled in at once
expect(await page.inputValue(tid('af-name')), '王小虎', 'name')
expect((await page.inputValue(tid('af-phone'))).replace(/\D/g, ''), '9171234567', 'number')
expect(await page.inputValue(tid('af-unit')), '12楼1203室', 'unit')
// the place of the book the address is, the most likely
await sheet.locator(`${tid('paste-place')}[data-best]:has-text("${garden.name}")`).waitFor()
await page.screenshot({ path: `${SHOTS}/ap11-paste-sheet.png` })
step('a pasted message is read by the server: its parts in colour, the form filled in, the book\'s place marked most likely')

// a part told to be something else: the message is read again
await part('name').click()
await sheet.locator(tid('paste-menu')).waitFor()
await sheet.locator(tid('paste-kind-none')).click()
await part('none').waitFor()
await page.waitForFunction(() => document.querySelector('[data-testid=af-name]').value === '')
await part('none').click()
await sheet.locator(tid('paste-kind-name')).click()
await part('name').waitFor()
await page.waitForFunction(() => document.querySelector('[data-testid=af-name]').value === '王小虎')
step('a part said to be nothing leaves the form, said to be the name again comes back')

// "识别得不对？告诉我们": the text goes to the platform, sealed, for 7 days (section 11)
await sheet.locator(tid('paste-wrong')).click()   // "send the text?" is accepted
await sheet.locator(tid('paste-reported')).waitFor()
step('"识别得不对" sends the pasted text to the platform once the customer says yes')

// the book's place: the pin goes there, to be confirmed
await sheet.locator(`${tid('paste-place')}:has-text("${garden.name}")`).click()
await sheet.waitFor({ state: 'detached' })
await page.locator(tid('pin-told')).waitFor()
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("${garden.name}")`).waitFor()
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.locator(`${tid('af-place')} b:has-text("${garden.name}")`).waitFor()
expect(await page.inputValue(tid('af-name')), '王小虎', 'name')
expect((await page.inputValue(tid('af-phone'))).replace(/\D/g, ''), '9171234567', 'number')
expect(await page.inputValue(tid('af-unit')), '12楼1203室', 'unit')
expect(await page.inputValue(tid('af-note')), '到楼下打电话', 'the rest is for the rider')
for (const x of ['name', 'phone', 'unit', 'note']) await page.waitForSelector(tid('af-got-' + x))
await page.click(tid('af-label-parents'))
await page.screenshot({ path: `${SHOTS}/ap12-paste-filled.png` })
// the form sends what was saved to the report without waiting for it (pasteSaved), so the
// platform's page below waits for that note to land
const savedNote = page.waitForResponse(r => /\/address-parse\/\d+\/saved$/.test(new URL(r.url()).pathname))
await page.click(tid('af-save'))
await page.waitForSelector(tid('address-form'), { state: 'detached' })
await savedNote
await page.click(tid('checkout-address'))
await page.locator(`${tid('address-row')}:has-text("父母家"):has-text("${garden.name}")`).waitFor()
step('the book\'s place picked: the pin goes there, confirmed the form has it all; "父母家" is kept')

// ---- the platform's "粘贴识别" page: the report, made into one of its cases with the numbers made up ----
await admin.goto(BASE + '/admin/address-paste')
await admin.waitForSelector(tid('paste-admin'))
const report = admin.locator(`${tid('paste-report')}:has-text("${garden.name}")`).first()
await report.waitFor()
const said = await report.innerText()
if (!said.includes('0917 123 4567') || !said.includes('顾客最后存的') || !said.includes('12楼1203室')) throw new Error('the report: ' + said)
await report.locator(tid('paste-to-case')).click()
await admin.waitForSelector(tid('paste-draft'))
const draftText = await admin.inputValue(tid('paste-draft-text'))
if (draftText.includes('123 4567') || !draftText.includes(garden.name) || !draftText.includes('到楼下打电话')) throw new Error('the draft: ' + draftText)
expect(await admin.inputValue(tid('paste-draft-name')), '王小虎', 'the name in the draft')
await admin.screenshot({ path: `${SHOTS}/ap12b-paste-admin.png` })
await admin.click(tid('paste-draft-save'))
const kase = admin.locator(`${tid('paste-case')}:has-text("${garden.name}")`)
await kase.waitFor()
await kase.locator('.ok-t').waitFor()
await admin.locator(`${tid('paste-report')}:has-text("${garden.name}")`).waitFor({ state: 'detached' })
await kase.locator(tid('paste-case-delete')).click()
await kase.waitFor({ state: 'detached' })
step('the platform sees the report with what was saved, makes it a case with the number made up (the report goes), the rules read it right')

// a new address: a map link pasted puts the pin where it says
await page.click(tid('address-new'))
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.waitForSelector(tid('af-paste-btn'))
const linkAt = [+(store.lat + 0.002).toFixed(4), +(store.lng + 0.001).toFixed(4)]
await page.click(tid('af-paste-btn'))
await page.fill(tid('af-paste-text'), `https://www.google.com/maps/place/PK${run}+Link/@${linkAt[0]},${linkAt[1]},17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d${linkAt[0]}!4d${linkAt[1]}`)
await page.click(tid('af-paste-go'))
await page.locator(`${tid('pin-told')}:has-text("地图链接")`).waitFor()
await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("PK${run} Link")`).waitFor()
await page.screenshot({ path: `${SHOTS}/ap14-paste-link.png` })
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.locator(`${tid('af-place')} b:has-text("PK${run} Link")`).waitFor()
step('a pasted map link puts the pin where it says, to be confirmed')

// words found and none of ours: "去搜索" with the address found
await page.click(tid('af-paste-btn'))
await page.fill(tid('af-paste-text'), 'Asten Residences Tower 2, Unit 5')
await page.click(tid('af-paste-go'))
await sheet.waitFor()
await page.click(tid('paste-search'))
await page.locator(`${tid('pin-search-tip')}:has-text("从粘贴的文字里找到这个地址")`).waitFor()
expect(await page.inputValue(tid('pin-search')), 'Asten Residences Tower 2', 'the address is looked up, not placed')
await page.click(tid('pin-search-cancel'))
await page.click(tid('pin-back'))
step('"去搜索" opens the search with the address found')

// the same address the customer saved: that one is used, no second copy (Q5)
await page.click(tid('af-paste-btn'))
await page.fill(tid('af-paste-text'), pasted)
await page.click(tid('af-paste-go'))
await sheet.waitFor()
await sheet.locator(`${tid('paste-place')}[data-mine]:has-text("${garden.name}")`).waitFor()
await page.screenshot({ path: `${SHOTS}/ap15-paste-saved.png` })
await sheet.locator(`${tid('paste-place')}[data-mine]`).click()
await page.waitForSelector(tid('address-form'), { state: 'detached' })
await page.locator(`${tid('checkout-address')}:has-text("${garden.name}")`).waitFor()
await page.click(tid('checkout-address'))
await page.locator(`${tid('address-row')}:has-text("${garden.name}")`).first().waitFor()
expect(await page.locator(`${tid('address-row')}:has-text("${garden.name}")`).count(), 1, 'no second copy of the saved address')
await page.click(tid('address-close'))
step('pasting an address the customer saved offers "你存过", which uses it as it is')

// ---- on a computer: the place list or the form on the left, the map on the right (section 12) ----
await page.setViewportSize({ width: 1280, height: 800 })
await page.reload()
await page.waitForSelector('.co[data-ready]')
await page.click(tid('checkout-address'))
await page.waitForSelector(tid('address-sheet'))
await page.click(tid('address-new'))
await row(garden.name).waitFor()
const box = async (sel) => page.locator(sel).first().boundingBox()
let [list, map] = [await box(tid('pin-list')), await box(tid('pin-map'))]
if (!list || !map || list.width > 440 || map.x < list.x + list.width - 2) throw new Error(`choosing: the places left, the map right: ${JSON.stringify({ list, map })}`)
expect(await page.locator(tid('af-name')).isVisible(), false, 'no form while choosing')
await page.screenshot({ path: `${SHOTS}/ap7-pc.png` })
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.waitForSelector(tid('af-name'))
const [formBox, mapNow] = [await box(tid('af-name')), await box(tid('pin-map'))]
if (!formBox || !mapNow || formBox.x > mapNow.x + 440) throw new Error(`the form left, the map right: ${JSON.stringify({ formBox, mapNow })}`)
await page.locator(`${tid('pin-bubble')}:has-text("骑手将送到这里")`).waitFor()
expect(await page.locator(tid('af-mini')).isVisible(), false, 'no small map: the big one is there')
await page.screenshot({ path: `${SHOTS}/ap13-pc-form.png` })
// a tap on the map, or on the address, goes back to choosing
await page.click(tid('pin-wake'))
await page.waitForSelector(tid('pin-list'))
expect(await page.locator(tid('af-name')).isVisible(), false, 'choosing again')
step('on a computer the place list, then the form, stand on the left of the map; a tap on the map chooses again')

// the book's two places go again, so that runs on one database do not pile up around the store
for (const p of [garden, court]) await admin.request.delete(`${BASE}/api/v1/admin/addresses/${p.id}`, { headers: H })

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
await ctx.close(); await actx.close()
await browser.close()
console.log('addresspick: all steps passed')

})().catch(e => { console.error(e); process.exit(1) })
