// A place asked for by name on the order desk (docs/ADDRESS_PLACE_DESIGN.md),
// against the stand-in for the Google Maps API (e2e/fake-google.js):
//   - with Places off, the geocoder answers "trump tower" with the street it
//     stands on: the desk says the answers are degraded and keeps the typed
//     name in front of the street;
//   - with Places on, the chosen place brings its full street address, in the
//     language of the store's country whatever the browser speaks, and "View"
//     opens that place by its id;
//   - a customer typing the same name in the map is offered that place from
//     the address book first, bare of the order it came from;
//   - the keys page tells which Google services answer.
// Usage: BASE_URL=http://localhost:8080 node e2e/placename.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const path = require('node:path')
const { openAddressMap } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`

async function open(flags) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN' })
  await ctx.addInitScript({ path: path.join(__dirname, 'fake-google.js') })
  await ctx.addInitScript(f => Object.assign(window, f), flags)
  // Whatever key the server has, the page gets one that selects the Google adapter.
  await ctx.route('**/api/v1/config', async route => {
    const r = await route.fetch()
    await route.fulfill({ response: r, json: { ...(await r.json()), maps_key: 'fake-google-key' } })
  })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return { ctx, page }
}
async function login(page, user) {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// ask types words for a new order; Google is asked by itself. row: its place shows (not so when it is ours already)
async function ask(page, words, row = true) {
  await page.goto(BASE + '/merchant/order/delivery')
  await page.waitForSelector(tid('manual-order'))
  await page.click(tid('mo-new-member'))
  await page.waitForSelector(tid('mo-temp'))
  const addr = page.locator(tid('mo-address'))
  await addr.click()
  await addr.pressSequentially(words, { delay: 20 })
  if (row) await page.waitForSelector(tid('mo-google'))
  else await page.waitForFunction(w => window.__fakeAsked.suggest.at(-1)?.input === w, words)
  return addr
}

// 1. Places is not enabled on the key.
{
  const { ctx, page } = await open({ __fakeGeocodes: true })
  await login(page, 'owner1')
  const addr = await ask(page, 'trump tower')
  await page.waitForSelector(tid('mo-weak'))
  expect(await page.locator(`${tid('mo-google')} b`).first().innerText(), 'trump tower', 'the typed name leads a geocoder answer')
  expect((await page.locator(`${tid('mo-google')} .muted`).first().innerText()).startsWith('Makati Ave, Makati City'), true, 'the street follows the name')
  const g = await page.evaluate(() => window.__fakeAsked.geocode.filter(x => x.address).at(-1).language)
  expect(g, 'en', 'the geocoder is asked in the language of the store\'s country')
  await page.screenshot({ path: `${SHOTS}/pn1-weak.png` })
  await page.click(`${tid('mo-google')} >> nth=0`)
  await page.waitForSelector(tid('mo-pinned'))
  expect((await addr.inputValue()).startsWith('trump tower, Makati Ave, Makati City'), true, 'the address keeps the typed name: ' + await addr.inputValue())
  step('with Places off the desk warns, and "trump tower" stays in front of the street the geocoder gives')

  // a typed street address that the geocoder repeats is not doubled
  await ask(page, '6750 Ayala Ave')
  expect(await page.locator(`${tid('mo-google')} b`).first().innerText(), '6750 Ayala Ave, PH', 'a street address stands as the geocoder wrote it')
  expect(await page.locator(`${tid('mo-google')} .muted`).count(), 0, 'no second line for a street address')
  step('a typed street address is not repeated as its own name')
  await ctx.close()
}

// 1b. Places is off and the geocoder makes out only the country ("6789" → "Philippines"):
// nothing to choose, as its pin would be the middle of the country.
{
  const { ctx, page } = await open({ __fakeGeocodes: true, __fakeCountry: true })
  await login(page, 'owner1')
  await page.goto(BASE + '/merchant/order/delivery')
  await page.waitForSelector(tid('manual-order'))
  await page.click(tid('mo-new-member'))
  await page.waitForSelector(tid('mo-temp'))
  await page.locator(tid('mo-address')).click()
  await page.locator(tid('mo-address')).pressSequentially('6789', { delay: 20 })
  await page.waitForSelector(tid('mo-weak'))
  expect(await page.locator(tid('mo-google')).count(), 0, 'the country offered as an address')
  await page.screenshot({ path: `${SHOTS}/pn1b-country.png` })
  step('an answer that is only the country is not offered as an address')
  await ctx.close()
}

// 1c. Enough of our own match: Google, paid for by the question, is asked only
// once the end of them is reached, by scrolling or with the keyboard; a list
// seen whole is at its end already (docs/ADDRESS_BOOK_DESIGN.md section 12).
{
  const { ctx, page } = await open({ __fakeGeocodes: true, __fakePlaces: true })
  await login(page, 'owner1')
  let hints = []
  await ctx.route('**/address-hints?*', r => r.fulfill({ json: { addresses: hints } }))
  const full = i => ({ line: `Salcedo Tower ${i}, ${i} Leviste St, Makati`, place_name: `Salcedo Tower ${i}`, place_id: `own-${i}`, unit: '', note: '', lat: 14.56, lng: 121.02,
    mine: false, kind: 'book', zone_name: '', fee: null, store_m: 900, uses: i })
  const asked = () => page.evaluate(() => window.__fakeAsked.suggest.length)
  const type = async () => {
    await page.goto(BASE + '/merchant/order/delivery')
    await page.waitForSelector(tid('manual-order'))
    await page.click(tid('mo-new-member'))
    await page.waitForSelector(tid('mo-temp'))
    await page.locator(tid('mo-address')).click()
    await page.locator(tid('mo-address')).pressSequentially('salcedo', { delay: 20 })
    await page.waitForFunction(n => document.querySelectorAll('[data-testid=mo-hint]').length === n, hints.length)
  }
  hints = [1, 2, 3, 4, 5, 6, 7].map(full)
  await type()
  await page.waitForTimeout(1200)
  expect(await asked(), 0, 'Google asked while the end of our seven is out of sight')
  expect(/更多|加载/.test(await page.locator(tid('mo-hints')).innerText()), false, 'a word about more or loading')
  await page.screenshot({ path: `${SHOTS}/pn1c-ours.png` })
  await page.locator(tid('mo-hints')).hover()
  await page.mouse.wheel(0, 2000)
  await page.waitForSelector(tid('mo-google'))
  expect(await asked(), 1, 'Google asked once at the end of the list')
  expect(await page.locator(`${tid('mo-hints')} .it`).evaluateAll(els => els.findIndex(e => e.dataset.testid === 'mo-google')), 7, 'Google\'s place comes after all of ours')
  // a press on the list's note leaves it open
  await page.mouse.wheel(0, 2000)
  await page.locator(`${tid('mo-hints')} .hint`).click({ position: { x: 20, y: 8 } })
  await page.waitForTimeout(400)
  expect(await page.locator(tid('mo-google')).isVisible(), true, 'the list after a press on its note')
  await page.screenshot({ path: `${SHOTS}/pn1c-end.png` })
  step('with seven of ours, Google is asked once, when the list is scrolled to its end')

  await type()
  for (let i = 0; i < 7; i++) await page.keyboard.press('ArrowDown')
  await page.waitForSelector(tid('mo-google'))
  await page.keyboard.press('ArrowDown')
  expect(await page.locator(`${tid('mo-hints')} .it.on`).getAttribute('data-testid'), 'mo-google', 'the next key down goes on to Google\'s place')
  step('the keyboard reaches Google\'s places below ours too')

  hints = [1, 2, 3, 4, 5].map(i => ({ ...full(i), line: `Salcedo ${i}`, place_name: '', place_id: '', lat: null, lng: null, store_m: null, uses: 0 }))
  await type()
  await page.waitForSelector(tid('mo-google'))
  step('five short ones, seen whole: Google\'s follow by themselves')
  await ctx.close()
}

// 2. Places is enabled.
{
  const { ctx, page } = await open({ __fakeGeocodes: true, __fakePlaces: true })
  await login(page, 'owner1')
  const addr = await ask(page, 'trump tower')
  expect(await page.locator(tid('mo-weak')).count(), 0, 'no warning when Places answers')
  expect(await page.locator(`${tid('mo-google')} b`).first().innerText(), 'trump tower', 'the place name')
  const q = await page.evaluate(() => { const r = window.__fakeAsked.suggest.at(-1); return r.language + '/' + r.includedRegionCodes.join() })
  expect(q, 'en/ph', 'suggestions are asked in the country\'s language, though the browser is Chinese')
  await page.screenshot({ path: `${SHOTS}/pn2-places.png` })
  await page.click(`${tid('mo-google')} >> nth=0`)
  await page.waitForSelector(tid('mo-pinned'))
  expect(await addr.inputValue(), 'trump tower, 1 Kalayaan Ave, Poblacion, Makati (en)', 'name, then the full street address in the language asked for')
  const d = await page.evaluate(() => window.__fakeAsked.details.at(-1))
  expect(d.id + '/' + d.language + '/' + d.fields.join(), 'place-1/en/location,formattedAddress,types', 'what is read of the chosen place')
  const href = await page.locator(tid('mo-view')).getAttribute('href')
  if (!/^https:\/\/www\.google\.com\/maps\/search\/\?api=1&query=-?\d+\.\d+,-?\d+\.\d+&query_place_id=place-1$/.test(href || '')) throw new Error('view link: ' + href)
  step(`a chosen place brings its full address in English; "View" opens ${href}`)

  // A named place asks for the unit (its name leads the address already).
  await page.waitForSelector(tid('mo-unit-ask'))
  await page.screenshot({ path: `${SHOTS}/pn4-unit-ask.png` })
  await page.fill(tid('mo-unit'), '32F Unit 3205')
  expect(await page.locator(tid('mo-unit-ask')).count(), 0, 'no reminder once a unit is typed')
  step('a named place reminds staff to ask for the unit')

  // The order carries the name: the done text, the order page and the ticket show name and unit first, the street after.
  const phone = '917' + String(Date.now()).slice(-7)
  await page.fill(tid('mo-phone'), phone)
  const who = 'PN' + phone.slice(-5)
  await page.fill(tid('mo-name'), who)
  await page.click(tid('mo-src-wechat'))
  await page.locator(tid('mo-pick')).fill('b1')
  await page.waitForSelector(`${tid('mo-pick-drop')} .it.on`)
  await page.locator(tid('mo-pick')).press('Enter')
  await page.waitForSelector(tid('mo-line'))
  await page.waitForFunction(() => !document.querySelector('[data-testid=mo-quote-error]'))
  await page.click(tid('mo-place'))
  await page.click(tid('mo-ask-ok'))
  await page.waitForSelector(tid('mo-done'))
  const text = await page.locator(tid('mo-done-text')).innerText()
  if (!text.includes('trump tower · 32F Unit 3205，1 Kalayaan Ave, Poblacion, Makati (en)')) throw new Error('the text for the customer: ' + text)
  await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
  await page.keyboard.press('Enter')
  await page.goto(BASE + '/merchant/orders')
  await page.locator('.ord', { hasText: who }).first().click()
  const at = page.locator(`${tid('detail-address')} ${tid('addr-text')}`).first()
  await at.waitFor()
  expect(await at.locator('.addr-name').innerText(), 'trump tower', 'the order page: name')
  expect((await at.locator('.addr-unit').innerText()).replace(/^[\s·]+/, ''), '32F Unit 3205', 'the order page: unit')
  expect(await at.locator('.addr-street').innerText(), '1 Kalayaan Ave, Poblacion, Makati (en)', 'the order page: street')
  const map = await page.locator('a[href*="query_place_id=place-1"]').count()
  expect(map > 0, true, 'the order page opens the place by its id')
  await page.screenshot({ path: `${SHOTS}/pn5-order.png` })
  step('the order shows "trump tower · 32F Unit 3205" first and the street below, here and in the text for the customer')

  // The next order for another number is offered the place from the address book, by name.
  await page.goto(BASE + '/merchant/order/delivery')
  await page.waitForSelector(tid('manual-order'))
  await page.click(tid('mo-new-member'))
  await page.waitForSelector(tid('mo-temp'))
  await addr.click()
  await addr.pressSequentially('trump', { delay: 20 })
  const hint = page.locator(`${tid('mo-hint')}[data-kind=book]`).first()
  await hint.waitFor()
  expect(await hint.locator('b').first().innerText(), 'trump tower', 'the address book offers the place by name')
  await page.screenshot({ path: `${SHOTS}/pn6-book.png` })
  await hint.click()
  expect((await addr.inputValue()).startsWith('trump tower'), true, 'a chosen book address brings its name: ' + await addr.inputValue())
  if (!/query_place_id=place-1$/.test(await page.locator(tid('mo-view')).getAttribute('href') || '')) throw new Error('view link of a book address')
  step('the address book offers the place by name on the next order, with its id')

  // typing something else forgets the place
  await addr.fill('somewhere else')
  expect(await page.locator(tid('mo-view')).getAttribute('href'), null, 'no view link once the address is retyped')

  // A building named by its number (brian 2026-12-22): in "6789 tower" nothing is the unit, and
  // Google is asked for all of it, not for "tower". In "4001 trump tower" 4001 still is the unit,
  // and Google is asked for all of it too, as typed.
  const suggested = () => page.evaluate(() => window.__fakeAsked.suggest.at(-1)?.input)
  await ask(page, '6789 tower')
  await page.waitForFunction(() => window.__fakeAsked.suggest.at(-1)?.input === '6789 tower', null, { timeout: 5000 }).catch(() => {})
  expect(await suggested(), '6789 tower', 'Google is asked for the whole name')
  expect(await page.locator(tid('unit-mark')).count(), 0, 'nothing marked as the unit')
  expect(await page.locator(tid('mo-unit')).inputValue(), '', 'the unit box stays empty')
  expect(await page.locator(`${tid('mo-google')} b`).first().innerText(), '6789 tower', 'the building by its whole name')
  await page.screenshot({ path: `${SHOTS}/pn8-number-name.png` })
  await ask(page, '4001 trump tower', false)
  await page.waitForTimeout(300)
  expect(await page.locator(tid('mo-google')).count(), 0, 'Google\'s place listed again though it is ours already')
  expect(await suggested(), '4001 trump tower', 'Google is asked for all that was typed')
  expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4001', 'the unit marked')
  expect(await page.locator(tid('mo-unit')).inputValue(), '4001', 'and in the unit box')
  step('Google is asked for all that was typed: "6789 tower" with no unit; "4001 trump tower" with its unit 4001 marked')
  await ctx.close()
}

// 2b. A customer typing in the map is offered the same place from the address
// book first, with nothing of the order it came from; Google's suggestions
// follow by themselves (docs/ADDRESS_PICK_DESIGN.md Q5), a place the book
// already listed not repeated.
{
  const { ctx, page } = await open({ __fakeGeocodes: true, __fakePlaces: true })
  await page.setViewportSize({ width: 390, height: 844 })
  const asked = [], seen = []
  page.on('response', async r => { if (/\/api\/v1\/address-suggest\?/.test(r.url())) { asked.push(r.url()); seen.push(await r.text().catch(() => '')) } })
  await page.goto(BASE + '/s/makati')
  await page.click('.item .stepper button.fill')
  await openAddressMap(page)
  await page.waitForSelector(tid('pin-result'))
  const googled = () => page.evaluate(() => window.__fakeAsked.suggest.length)
  const before = await googled()
  await page.fill(tid('pin-search'), 'trump tower')
  const own = page.locator(`${tid('pin-results')} ${tid('pin-place')}[data-own]`).first()
  await own.waitFor()
  expect(await own.locator('.nm').innerText(), 'trump tower', 'the book\'s place, by name')
  // its street under the name, and how far it is from the pin
  const under = await own.locator('.d').innerText()
  if (!/^1 Kalayaan Ave, Poblacion, Makati \(en\)( · [\d.]+ (米|公里))?$/.test(under)) throw new Error('its street under the name: ' + under)
  if (!asked.some(u => u.includes('q=trump') && u.includes('slug=makati'))) throw new Error('asked: ' + asked.join(' '))
  const body = seen.join('\n')
  for (const secret of ['3205', '32F', '"unit":"3', 'phone', 'zone_name":"M']) if (body.includes(secret)) throw new Error(`the customer was sent "${secret}": ${body}`)
  await page.waitForFunction(n => window.__fakeAsked.suggest.length === n, before + 1)
  await page.waitForSelector(tid('pin-results') + ' .pk-empty', { state: 'detached' })
  // the stand-in answers with the very place the book has (same Google id): it is not listed twice
  const rows = page.locator(`${tid('pin-results')} ${tid('pin-place')}`)
  expect(await rows.count(), await page.locator(`${tid('pin-results')} ${tid('pin-place')}[data-own]`).count(), 'a place the book already listed is not repeated')
  expect(await page.locator(tid('pin-more-head')).count(), 0, 'nothing more of Google\'s to list')
  await page.screenshot({ path: `${SHOTS}/pn7-customer-book.png` })
  step('a customer typing "trump tower" is offered the address book\'s place first, with no unit or phone; Google follows by itself and does not repeat it')

  await own.click()
  await page.locator(`${tid('pin-list')} ${tid('pin-place')}.on:has-text("trump tower")`).waitFor()
  await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
  step('choosing the book\'s place goes back to the map, the pin there and the place chosen')

  await page.fill(tid('pin-search'), 'qqzz nowhere')
  await page.locator(`${tid('pin-results')} ${tid('pin-place')}:has-text("qqzz nowhere")`).waitFor()
  expect(await page.locator(`${tid('pin-results')} ${tid('pin-place')}[data-own]`).count(), 0, 'nothing of the book')
  expect(await googled(), before + 2, 'Google is asked once more')
  await page.waitForSelector(tid('pin-google'))
  step('with nothing in the address book, Google\'s suggestions are listed, with its name under them')
  await ctx.close()
}

// 3. The keys page says which services answer.
for (const [flags, want] of [[{ __fakeGeocodes: true }, 'false'], [{ __fakeGeocodes: true, __fakePlaces: true }, 'true']]) {
  const { ctx, page } = await open(flags)
  await login(page, 'admin')
  await page.goto(BASE + '/admin/settings')
  await page.click(tid('g-check-run'))
  await page.waitForSelector(`${tid('g-check')} [data-svc=places]`)
  expect(await page.locator(`${tid('g-check')} [data-svc=maps]`).getAttribute('data-ok'), 'true', 'maps')
  expect(await page.locator(`${tid('g-check')} [data-svc=geocoding]`).getAttribute('data-ok'), 'true', 'geocoding')
  expect(await page.locator(`${tid('g-check')} [data-svc=places]`).getAttribute('data-ok'), want, 'places')
  await page.locator('[data-group=maps]').screenshot({ path: `${SHOTS}/pn3-check-${want}.png` })
  await ctx.close()
}
step('the keys page tells Places on from Places off')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('placename: all steps passed')

})().catch(e => { console.error(e); process.exit(1) })
