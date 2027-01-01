// The parts of a page that come down when they are first shown
// (docs/MERCHANT_PERF_DESIGN.md SD3, SD5, SD7): on a bad connection the order
// desk's edit dialog fails twice, says so in a small box and opens by itself,
// the page still the one it was (scripts/parts.mjs: Chrome before 159 does not
// ask again for a script that failed); after an update that took the old file away
// the page is loaded again, once, and the dialog opens. The shared file whose
// name stays, assets/core.js, is asked about each time and not sent again. A
// staff page shows grey blocks until it is there, the sign-in page none.
// Usage: BASE_URL=http://localhost:8080 node e2e/deskparts.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const errors = []
const step = s => console.log('✓ ' + s)
const tid = id => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
async function open(opts) {
  const ctx = await browser.newContext({ locale: 'zh-CN', serviceWorkers: 'block', ...opts })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`${page.url()}: ${e.message}`))
  return page
}

const cust = await open({ viewport: { width: 390, height: 844 } })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
expect(!(await cust.evaluate(() => document.documentElement.dataset.frame)), 'a customer page has no grey blocks')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '黄小姐', unit: '12F' })
await cust.waitForSelector('.totals')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()

// ---- the grey blocks ----
const desk = await open({ viewport: { width: 1440, height: 900 } })
// a visitor who saves data: the desk does not bring the dialogs down by itself
// after two seconds (lazyPart.ts soon), so what fails here is what was pressed
await desk.context().addInitScript(() => Object.defineProperty(navigator, 'connection', { value: { saveData: true }, configurable: true }))
const frames = []
await desk.exposeFunction('sawFrame', f => frames.push(f))
await desk.addInitScript(() => {
  const look = () => window.sawFrame(document.documentElement.dataset.frame || '')
  new MutationObserver(look).observe(document, { subtree: true, attributes: true, attributeFilter: ['data-frame'] })
})
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login$/.test(u.pathname))
expect(!frames.length, `the sign-in page has no grey blocks: ${frames}`)

const answers = []
desk.on('response', r => { if (new URL(r.url()).pathname === '/assets/core.js') answers.push(`${r.status()} ${r.headers()['cache-control']}`) })
const part = '**/assets/OrderEditPanel-*.js'
let fails = 0, looks = 0
// first an error page in its place, which has a size as the file does (review 1184f67 F33-1), then no answer
await desk.route(part, r => fails < 2 ? (fails++ ? r.abort('connectionreset') : r.fulfill({ status: 502, contentType: 'text/html', body: '<html><body>502 Bad Gateway</body></html>' })) : r.continue())
await desk.route('**/assets/OrderEditPanel-*.css', r => looks < 1 ? (looks++, r.abort('connectionreset')) : r.continue()) // its looks once
const toOrder = async () => {
  await desk.click(`.ord:has-text("${orderNo}")`)
  await desk.waitForSelector(tid('oe-open-place'))
}
await desk.goto(BASE + '/merchant/orders')
await desk.waitForSelector(`.ord:has-text("${orderNo}")`)
expect(frames[0] === 'office' && !(await desk.evaluate(() => document.documentElement.dataset.frame)), `the grey blocks came and went: ${frames}`)
expect(answers.every(a => /no-cache/.test(a)), `core.js is asked about each time: ${answers}`)
step('a staff page shows grey blocks until it is there; the sign-in page and the customers have none')

// ---- a bad connection ----
await toOrder()
await desk.evaluate(() => { window.stillThisPage = true })
await desk.click(tid('oe-open-place'))
await desk.waitForSelector(`${tid('lazy-wait')}:has-text("正在重试")`)
await desk.waitForSelector(tid('oe-panel'))
expect(fails === 2 && await desk.evaluate(() => window.stillThisPage), `the same page after ${fails} failures`)
expect(looks === 1 && await desk.evaluate(() => [...document.styleSheets].some(s => /OrderEditPanel/.test(s.href))), 'the dialog has its looks')
expect(!(await desk.locator(tid('lazy-wait')).count()), 'the box is gone')
step('a dialog that did not come down says so, tries again and opens; the page is not loaded again')

// ---- left while it is still on its way: nobody waits for it, so it is not asked for any more (review 1184f67 F33-6) ----
{
  const page = await desk.context().newPage()
  page.on('pageerror', e => errors.push(`${page.url()}: ${e.message}`))
  let asked = 0
  await page.route(part, r => { asked++; return r.fulfill({ status: 502, contentType: 'text/html', body: '502' }) })
  await page.goto(BASE + '/merchant/orders')
  await page.click(`.ord:has-text("${orderNo}")`)
  await page.click(tid('oe-open-place'))
  await page.waitForSelector(`${tid('lazy-wait')}:has-text("正在重试")`)
  await page.evaluate(() => { window.stillThisPage = true })
  await page.evaluate(() => { history.pushState(history.state, '', '/merchant/menu'); dispatchEvent(new PopStateEvent('popstate', { state: history.state })) })
  await page.waitForSelector(tid('lazy-wait'), { state: 'detached' })
  const at = asked
  await page.waitForTimeout(7000)
  expect(asked <= at + 1 && await page.evaluate(() => window.stillThisPage), `a dialog nobody waits for is asked for ${asked - at} more times`)
  await page.close()
  step('a dialog left while it was on its way is not asked for any more')
}

// ---- an update while the page is open: its files are gone, the page names another script ----
const updated = r => r.request().resourceType() === 'fetch' ? r.fulfill({ contentType: 'text/html', body: '<!doctype html><div id="app"></div><script type="module" src="/assets/index-00000000.js"></script>' }) : r.fallback()
const page2 = await desk.context().newPage() // a page that has not brought the dialog down yet
page2.on('pageerror', e => errors.push(`${page2.url()}: ${e.message}`))
let gone = true, loads = 0
page2.on('load', () => { loads++ })
await page2.route(part, r => gone ? r.fulfill({ status: 404, body: '' }) : r.fallback())
await page2.route('**/merchant/orders*', updated)
await page2.goto(BASE + '/merchant/orders')
await page2.click(`.ord:has-text("${orderNo}")`)
const again = page2.waitForEvent('load')
await page2.click(tid('oe-open-place'))
await again
gone = false
await page2.waitForSelector(`.ord:has-text("${orderNo}")`)
expect(loads === 2, `loaded again once, not ${loads - 1} times`)
await page2.click(`.ord:has-text("${orderNo}")`)
await page2.click(tid('oe-open-place'))
await page2.waitForSelector(tid('oe-panel'))
step('after an update the page is loaded again once and the dialog opens')

expect(!errors.length, errors.join('\n'))
await browser.close()
console.log('deskparts: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
